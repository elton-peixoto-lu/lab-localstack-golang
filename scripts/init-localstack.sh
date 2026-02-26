#!/bin/sh
# Provisiona API Gateway V2 (HTTP + WebSocket), Lambda e Authorizer no LocalStack.
# Executado dentro do container init. Use: aws --endpoint-url $ENDPOINT (ou instale $AWSCMD).

set -e
export AWS_ACCESS_KEY_ID=test
export AWS_SECRET_ACCESS_KEY=test
export AWS_DEFAULT_REGION=us-east-1
ENDPOINT="${LOCALSTACK_ENDPOINT:-http://localstack:4566}"
KEYCLOAK_URL="${KEYCLOAK_URL:-http://keycloak:8080}"
export AWS_ENDPOINT_URL=$ENDPOINT

# Aguardar Keycloak ficar respondendo (porta 8080 ou 9000)
echo "==> Aguardando Keycloak ficar pronto..."
i=0
while [ $i -lt 40 ]; do
  if curl -sf --connect-timeout 2 "${KEYCLOAK_URL}/health/ready" >/dev/null 2>&1; then
    echo "==> Keycloak pronto."
    break
  fi
  if curl -sf --connect-timeout 2 "${KEYCLOAK_URL%:8080}:9000/health/ready" >/dev/null 2>&1; then
    echo "==> Keycloak pronto (porta 9000)."
    break
  fi
  code=$(curl -s -o /dev/null -w "%{http_code}" --connect-timeout 2 "${KEYCLOAK_URL}/" 2>/dev/null || echo "000")
  if [ "$code" = "200" ] || [ "$code" = "302" ] || [ "$code" = "301" ]; then
    echo "==> Keycloak pronto (HTTP $code)."
    break
  fi
  i=$((i + 1))
  if [ $i -eq 40 ]; then
    echo "==> Keycloak nÃ£o respondeu a tempo; continuando mesmo assim."
  fi
  sleep 3
done

# Usar awslocal se existir, senÃ£o aws com --endpoint-url
if command -v awslocal >/dev/null 2>&1; then
  AWSCMD() { awslocal "$@"; }
else
  AWSCMD() { aws --endpoint-url "$ENDPOINT" "$@"; }
fi

echo "==> Configurando AWS CLI para LocalStack em $ENDPOINT"

# Criar role para Lambda (LocalStack aceita qualquer ARN de role)
ROLE_ARN="arn:aws:iam::000000000000:role/lambda-role"
AWSCMD iam create-role --role-name lambda-role --assume-role-policy-document '{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Service":"lambda.amazonaws.com"},"Action":"sts:AssumeRole"}]}' 2>/dev/null || true

# 1) Criar Lambda do Authorizer (usar zip se existir, senÃ£o criar uma Lambda placeholder em Node para o lab)
if [ -f /dist/function.zip ]; then
  echo "==> Criando Lambda Authorizer a partir de /dist/function.zip (Go)"
  AWSCMD lambda create-function \
    --function-name authorizer \
    --runtime provided.al2 \
    --handler bootstrap \
    --zip-file fileb:///dist/function.zip \
    --role "$ROLE_ARN" \
    --timeout 30 \
    --environment "Variables={KEYCLOAK_URL=${KEYCLOAK_URL:-http://keycloak:8080},KEYCLOAK_REALM=${KEYCLOAK_REALM:-lab-realm}}" \
    --no-cli-pager 2>/dev/null || AWSCMD lambda update-function-code --function-name authorizer --zip-file fileb:///dist/function.zip --no-cli-pager
else
  echo "==> /dist/function.zip nÃ£o encontrado. Criando Lambda Authorizer placeholder (Node)."
  echo 'exports.handler = async (e) => ({ isAuthorized: !!e.headers?.Authorization });' > /tmp/authorizer.js
  zip -q -j /tmp/authorizer.zip /tmp/authorizer.js
  AWSCMD lambda create-function \
    --function-name authorizer \
    --runtime nodejs18.x \
    --handler authorizer.handler \
    --zip-file fileb:///tmp/authorizer.zip \
    --role "$ROLE_ARN" \
    --timeout 30 \
    --no-cli-pager 2>/dev/null || true
fi

# 2) Lambda de backend (resposta HTTP e WebSocket)
echo "==> Criando Lambda de backend (hello)"
echo 'exports.handler = async (e) => ({ statusCode: 200, body: JSON.stringify({ message: "Hello from Lambda", event: e.requestContext }) });' > /tmp/backend.js
zip -q -j /tmp/backend.zip /tmp/backend.js
AWSCMD lambda create-function \
  --function-name backend \
  --runtime nodejs18.x \
  --handler backend.handler \
  --zip-file fileb:///tmp/backend.zip \
  --role "$ROLE_ARN" \
  --timeout 10 \
  --no-cli-pager 2>/dev/null || AWSCMD lambda update-function-code --function-name backend --zip-file fileb:///tmp/backend.zip --no-cli-pager

# Dar permissÃ£o ao API Gateway invocar as Lambdas (permissão genérica inicial)
AWSCMD lambda add-permission --function-name authorizer --statement-id apigw-gen --action lambda:InvokeFunction --principal apigateway.amazonaws.com 2>/dev/null || true
AWSCMD lambda add-permission --function-name backend --statement-id apigw-backend --action lambda:InvokeFunction --principal apigateway.amazonaws.com 2>/dev/null || true

# 3) API Gateway V1 REST API (disponivel no plano Free do LocalStack)
echo "==> Criando API Gateway REST API (v1)"
API_ID=$(AWSCMD apigateway create-rest-api --name "lab-http-api" --no-cli-pager --query 'id' --output text)
ROOT_ID=$(AWSCMD apigateway get-resources --rest-api-id "$API_ID" --no-cli-pager --query 'items[0].id' --output text)

# Authorizer Lambda: REQUEST type (sem identity-source para forçar invocação no LocalStack).
# IMPORTANTE: sem identity-source para forçar invocação no LocalStack (issue #10636).
# Com authorizer-result-ttl-in-seconds 0, o identity-source é opcional na AWS.
# No LocalStack, sem identity-source o authorizer é sempre invocado.
# REQUEST type permite acesso completo ao request (headers, query, etc).
AUTH_URI="arn:aws:apigateway:us-east-1:lambda:path/2015-03-31/functions/arn:aws:lambda:us-east-1:000000000000:function:authorizer/invocations"
AUTHORIZER_ID=$(AWSCMD apigateway create-authorizer \
  --rest-api-id "$API_ID" \
  --name "keycloak-authorizer" \
  --type REQUEST \
  --authorizer-uri "$AUTH_URI" \
  --authorizer-result-ttl-in-seconds 0 \
  --no-cli-pager --query 'id' --output text)

# Atualizar permissão Lambda com source-arn específico deste authorizer (pode ser necessário no LocalStack)
AUTHORIZER_ARN="arn:aws:execute-api:us-east-1:000000000000:${API_ID}/authorizers/${AUTHORIZER_ID}"
AWSCMD lambda remove-permission --function-name authorizer --statement-id apigw-authorizer 2>/dev/null || true
AWSCMD lambda add-permission --function-name authorizer --statement-id apigw-authorizer --action lambda:InvokeFunction --principal apigateway.amazonaws.com --source-arn "$AUTHORIZER_ARN" 2>/dev/null || true

# GET / com authorizer: o backend so e invocado apos o authorizer retornar Allow (token valido Keycloak)
BACKEND_URI="arn:aws:apigateway:us-east-1:lambda:path/2015-03-31/functions/arn:aws:lambda:us-east-1:000000000000:function:backend/invocations"
AWSCMD apigateway put-method --rest-api-id "$API_ID" --resource-id "$ROOT_ID" --http-method GET --authorization-type CUSTOM --authorizer-id "$AUTHORIZER_ID" --no-cli-pager

# Aguardar um pouco antes de criar integration (pode ajudar no LocalStack)
sleep 1

AWSCMD apigateway put-integration --rest-api-id "$API_ID" --resource-id "$ROOT_ID" --http-method GET --type AWS_PROXY --integration-http-method POST --uri "$BACKEND_URI" --no-cli-pager

# Aguardar antes do deployment (garantir que tudo está configurado)
sleep 1

# Deploy stage dev (importante: fazer deployment APOS configurar authorizer e permissões)
AWSCMD apigateway create-deployment --rest-api-id "$API_ID" --stage-name "dev" --no-cli-pager 2>/dev/null || true

echo ""
echo "==> REST API ID: $API_ID"
echo "    Endpoint:  http://localhost:4566/_aws/execute-api/${API_ID}/dev/"
echo "    Ou: http://${API_ID}.execute-api.localhost.localstack.cloud:4566/dev/"
echo ""
echo "==> Concluido. Para obter token Keycloak:"
echo "    curl -s -X POST http://localhost:8080/realms/lab-realm/protocol/openid-connect/token -d 'grant_type=password&client_id=lab-api-client&username=dev&password=dev123' -H 'Content-Type: application/x-www-form-urlencoded'"
echo "    (Realm: Admin Console http://localhost:8080 -> Create realm -> Import realm-lab.json)"
echo ""
