// Lambda Authorizer para API Gateway (REST v1 e V2, incluindo WebSocket $connect).
// A autorizacao so e concedida quando o token e um JWT VALIDO emitido pelo Keycloak:
// validacao via JWKS (assinatura), issuer do realm e expiracao. Token ausente, invalido
// ou expirado resulta em Deny (403).
// Aceita token em: Authorization (Bearer xxx), ou Sec-WebSocket-Protocol (ex.: "chat, bearer.<jwt>").
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/aws/aws-lambda-go/events"
	"github.com/aws/aws-lambda-go/lambda"
	"github.com/lestrrat-go/jwx/v2/jwk"
	"github.com/lestrrat-go/jwx/v2/jwt"
)

const (
	authHeaderPrefix = "Bearer "
)

// getAuthFromHeaders obtém o valor do header Authorization (case-insensitive).
func getAuthFromHeaders(headers map[string]string, multiValue map[string][]string) string {
	if headers != nil {
		for k, v := range headers {
			if strings.EqualFold(k, "Authorization") && v != "" {
				return strings.TrimSpace(v)
			}
		}
	}
	if multiValue != nil {
		for k, vals := range multiValue {
			if strings.EqualFold(k, "Authorization") && len(vals) > 0 && vals[0] != "" {
				return strings.TrimSpace(vals[0])
			}
		}
	}
	return ""
}

// getHeader retorna o valor de um header (case-insensitive).
func getHeader(headers map[string]string, key string) string {
	if headers == nil {
		return ""
	}
	for k, v := range headers {
		if strings.EqualFold(k, key) && v != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// extractBearerFromProtocol extrai o JWT do Sec-WebSocket-Protocol no formato "chat, bearer.<JWT>" (WebSocket $connect).
func extractBearerFromProtocol(proto string) string {
	for _, p := range strings.Split(proto, ",") {
		p = strings.TrimSpace(p)
		if len(p) > 7 && strings.EqualFold(p[:7], "bearer.") {
			return strings.TrimSpace(p[7:])
		}
	}
	return ""
}

// getTokenFromRequestHeaders obtém o JWT de Authorization (Bearer xxx) ou de Sec-WebSocket-Protocol (bearer.<jwt>).
// Usado para WebSocket $connect, onde o cliente pode enviar o token no protocol.
func getTokenFromRequestHeaders(headers map[string]string, multiValue map[string][]string) string {
	auth := getAuthFromHeaders(headers, multiValue)
	if auth != "" {
		if strings.HasPrefix(auth, authHeaderPrefix) {
			return strings.TrimSpace(strings.TrimPrefix(auth, authHeaderPrefix))
		}
	}
	proto := getHeader(headers, "Sec-WebSocket-Protocol")
	if proto != "" {
		if t := extractBearerFromProtocol(proto); t != "" {
			return t
		}
	}
	return ""
}

var (
	keycloakURL string
	keycloakRealm string
	jwksCache   jwk.Set
)

func init() {
	keycloakURL = getEnv("KEYCLOAK_URL", "http://keycloak:8080")
	keycloakRealm = getEnv("KEYCLOAK_REALM", "lab-realm")
}

func getEnv(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}

// fetchJWKS obtém as chaves públicas do Keycloak para validar JWT.
func fetchJWKS(ctx context.Context) (jwk.Set, error) {
	if jwksCache != nil {
		return jwksCache, nil
	}
	url := fmt.Sprintf("%s/realms/%s/protocol/openid-connect/certs", keycloakURL, keycloakRealm)
	set, err := jwk.Fetch(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("fetch JWKS: %w", err)
	}
	jwksCache = set
	return set, nil
}

// validateToken valida o JWT usando JWKS do Keycloak.
// Aceita issuer keycloak:8080 (Lambda no LocalStack) ou localhost:8080 (token obtido do host).
func validateToken(ctx context.Context, tokenStr string) (jwt.Token, error) {
	set, err := fetchJWKS(ctx)
	if err != nil {
		return nil, err
	}
	expectedIssuer1 := fmt.Sprintf("%s/realms/%s", keycloakURL, keycloakRealm)
	expectedIssuer2 := fmt.Sprintf("http://localhost:8080/realms/%s", keycloakRealm)

	token, err := jwt.Parse(
		[]byte(tokenStr),
		jwt.WithKeySet(set),
		jwt.WithValidate(false),
	)
	if err != nil {
		return nil, err
	}
	issuer, _ := token.Get("iss")
	issuerStr, ok := issuer.(string)
	if !ok || (issuerStr != expectedIssuer1 && issuerStr != expectedIssuer2) {
		return nil, fmt.Errorf("invalid issuer: got %v", issuer)
	}
	if err := jwt.Validate(token); err != nil {
		return nil, err
	}
	return token, nil
}

// handleAPIGatewayV2Request processa o evento de authorizer do API Gateway V2 (formato SIMPLE).
// Usado em WebSocket $connect: aceita Authorization ou Sec-WebSocket-Protocol (bearer.<jwt>).
func handleAPIGatewayV2Request(ctx context.Context, event events.APIGatewayV2CustomAuthorizerV1Request) (events.APIGatewayV2CustomAuthorizerSimpleResponse, error) {
	deny := events.APIGatewayV2CustomAuthorizerSimpleResponse{IsAuthorized: false}
	tokenStr := strings.TrimSpace(event.AuthorizationToken)
	if tokenStr != "" && strings.HasPrefix(tokenStr, authHeaderPrefix) {
		tokenStr = strings.TrimSpace(strings.TrimPrefix(tokenStr, authHeaderPrefix))
	}
	if tokenStr == "" && event.Headers != nil {
		tokenStr = getTokenFromRequestHeaders(event.Headers, nil)
	}
	if tokenStr == "" {
		log.Println("authorizer: missing token (Authorization or Sec-WebSocket-Protocol)")
		return deny, nil
	}
	token, err := validateToken(ctx, tokenStr)
	if err != nil {
		log.Printf("authorizer: token validation failed: %v", err)
		return deny, nil
	}
	ctxMap := map[string]interface{}{"sub": token.Subject()}
	if pc := token.PrivateClaims(); pc != nil {
		if sc, ok := pc["scope"]; ok {
			if s, ok := sc.(string); ok {
				ctxMap["scope"] = s
			}
		}
	}
	return events.APIGatewayV2CustomAuthorizerSimpleResponse{
		IsAuthorized: true,
		Context:      ctxMap,
	}, nil
}

// handleAPIGatewayV2RequestV2 é o formato REQUEST (com routeArn etc). Usado em WebSocket $connect.
// Aceita token em Authorization (Bearer xxx) ou Sec-WebSocket-Protocol (chat, bearer.<jwt>).
func handleAPIGatewayV2RequestV2(ctx context.Context, event events.APIGatewayV2CustomAuthorizerV2Request) (events.APIGatewayV2CustomAuthorizerIAMPolicyResponse, error) {
	deny := events.APIGatewayV2CustomAuthorizerIAMPolicyResponse{
		PrincipalID: "unauthorized",
		PolicyDocument: events.APIGatewayCustomAuthorizerPolicy{
			Version: "2012-10-17",
			Statement: []events.IAMPolicyStatement{
				{
					Action:   []string{"execute-api:Invoke"},
					Effect:   "Deny",
					Resource: []string{event.RouteArn},
				},
			},
		},
	}
	tokenStr := getTokenFromRequestHeaders(event.Headers, nil)
	if tokenStr == "" {
		log.Println("authorizer: deny - missing token (V2 REQUEST: use Authorization or Sec-WebSocket-Protocol)")
		return deny, nil
	}
	token, err := validateToken(ctx, tokenStr)
	if err != nil {
		log.Printf("authorizer: deny - token validation failed (V2 REQUEST): %v", err)
		return deny, nil
	}
	// Allow: resource arn para a rota
	resourceARN := event.RouteArn
	if idx := strings.Index(resourceARN, "/"); idx != -1 {
		resourceARN = resourceARN[:idx] + "/*"
	}
	return events.APIGatewayV2CustomAuthorizerIAMPolicyResponse{
		PrincipalID: token.Subject(),
		PolicyDocument: events.APIGatewayCustomAuthorizerPolicy{
			Version: "2012-10-17",
			Statement: []events.IAMPolicyStatement{
				{
					Action:   []string{"execute-api:Invoke"},
					Effect:   "Allow",
					Resource: []string{resourceARN},
				},
			},
		},
		Context: map[string]interface{}{
			"sub": token.Subject(),
		},
	}, nil
}

// handleAPIGatewayV1RequestTypeRequest é o formato REQUEST do REST API v1 (methodArn).
// Aceita Authorization ou Sec-WebSocket-Protocol para compatibilidade.
func handleAPIGatewayV1RequestTypeRequest(ctx context.Context, event events.APIGatewayCustomAuthorizerRequestTypeRequest) (events.APIGatewayCustomAuthorizerResponse, error) {
	deny := events.APIGatewayCustomAuthorizerResponse{
		PrincipalID: "unauthorized",
		PolicyDocument: events.APIGatewayCustomAuthorizerPolicy{
			Version: "2012-10-17",
			Statement: []events.IAMPolicyStatement{
				{Action: []string{"execute-api:Invoke"}, Effect: "Deny", Resource: []string{event.MethodArn}},
			},
		},
	}
	tokenStr := getTokenFromRequestHeaders(event.Headers, event.MultiValueHeaders)
	if tokenStr == "" {
		log.Println("authorizer: deny - missing token (REST v1 REQUEST)")
		return deny, nil
	}
	token, err := validateToken(ctx, tokenStr)
	if err != nil {
		log.Printf("authorizer: deny - token validation failed (REST v1): %v", err)
		return deny, nil
	}
	resourceARN := event.MethodArn
	if idx := strings.Index(resourceARN, "/"); idx != -1 {
		resourceARN = resourceARN[:idx] + "/*"
	}
	return events.APIGatewayCustomAuthorizerResponse{
		PrincipalID: token.Subject(),
		PolicyDocument: events.APIGatewayCustomAuthorizerPolicy{
			Version: "2012-10-17",
			Statement: []events.IAMPolicyStatement{
				{Action: []string{"execute-api:Invoke"}, Effect: "Allow", Resource: []string{resourceARN}},
			},
		},
		Context: map[string]interface{}{"sub": token.Subject()},
	}, nil
}

// denyRESTV1FromMethodArn constrói resposta Deny para REST API v1 a partir do methodArn.
func denyRESTV1FromMethodArn(methodArn string) events.APIGatewayCustomAuthorizerResponse {
	return events.APIGatewayCustomAuthorizerResponse{
		PrincipalID: "unauthorized",
		PolicyDocument: events.APIGatewayCustomAuthorizerPolicy{
			Version: "2012-10-17",
			Statement: []events.IAMPolicyStatement{
				{Action: []string{"execute-api:Invoke"}, Effect: "Deny", Resource: []string{methodArn}},
			},
		},
	}
}

// handleAPIGatewayTokenAuthorizer processa TOKEN authorizer (REST API v1).
func handleAPIGatewayTokenAuthorizer(ctx context.Context, event events.APIGatewayCustomAuthorizerRequest) (events.APIGatewayCustomAuthorizerResponse, error) {
	deny := events.APIGatewayCustomAuthorizerResponse{
		PrincipalID: "unauthorized",
		PolicyDocument: events.APIGatewayCustomAuthorizerPolicy{
			Version: "2012-10-17",
			Statement: []events.IAMPolicyStatement{
				{Action: []string{"execute-api:Invoke"}, Effect: "Deny", Resource: []string{event.MethodArn}},
			},
		},
	}
	tokenStr := strings.TrimSpace(event.AuthorizationToken)
	if tokenStr == "" {
		log.Println("authorizer: deny - missing AuthorizationToken (TOKEN)")
		return deny, nil
	}
	// Remove "Bearer " se presente
	tokenStr = strings.TrimPrefix(tokenStr, authHeaderPrefix)
	if tokenStr == "" {
		log.Println("authorizer: deny - AuthorizationToken sem Bearer (TOKEN)")
		return deny, nil
	}
	token, err := validateToken(ctx, tokenStr)
	if err != nil {
		log.Printf("authorizer: deny - token validation failed (TOKEN): %v", err)
		return deny, nil
	}
	// Usar MethodArn diretamente (como no projeto de referência)
	// Para Allow, podemos usar o MethodArn completo ou expandir para /* conforme necessário
	resourceARN := event.MethodArn
	// Expandir para permitir todas as rotas do stage (padrão AWS)
	if idx := strings.Index(resourceARN, "/"); idx != -1 {
		// Formato: arn:aws:execute-api:region:account:api-id/stage/HTTP_METHOD/resource
		// Expandir para: arn:aws:execute-api:region:account:api-id/stage/*
		parts := strings.SplitN(resourceARN, "/", 3)
		if len(parts) >= 2 {
			resourceARN = parts[0] + "/" + parts[1] + "/*"
		}
	}
	log.Printf("authorizer: allow - token válido (TOKEN, sub: %s, resource: %s)", token.Subject(), resourceARN)
	return events.APIGatewayCustomAuthorizerResponse{
		PrincipalID: token.Subject(),
		PolicyDocument: events.APIGatewayCustomAuthorizerPolicy{
			Version: "2012-10-17",
			Statement: []events.IAMPolicyStatement{
				{Action: []string{"execute-api:Invoke"}, Effect: "Allow", Resource: []string{resourceARN}},
			},
		},
		Context: map[string]interface{}{"sub": token.Subject()},
	}, nil
}

// Handler genérico: detecta o tipo de evento (TOKEN, REQUEST V2, REST API v1, ou SIMPLE).
func handler(ctx context.Context, rawEvent json.RawMessage) (interface{}, error) {
	log.Printf("authorizer: recebido evento (tamanho: %d bytes)", len(rawEvent))
	// Log primeiro trecho do evento para debug (sem expor token completo)
	if len(rawEvent) > 0 && len(rawEvent) < 500 {
		log.Printf("authorizer: evento raw (primeiros 200 chars): %s", string(rawEvent[:min(200, len(rawEvent))]))
	}
	// Tenta como TOKEN authorizer (REST API v1) - mais simples e pode funcionar melhor no LocalStack
	var tokenAuth events.APIGatewayCustomAuthorizerRequest
	if err := json.Unmarshal(rawEvent, &tokenAuth); err == nil && tokenAuth.Type == "TOKEN" && tokenAuth.MethodArn != "" {
		log.Printf("authorizer: detectado formato TOKEN (methodArn: %s)", tokenAuth.MethodArn)
		return handleAPIGatewayTokenAuthorizer(ctx, tokenAuth)
	}
	// Tenta como REQUEST V2 (com routeArn - HTTP API)
	var v2 events.APIGatewayV2CustomAuthorizerV2Request
	if err := json.Unmarshal(rawEvent, &v2); err == nil && v2.RouteArn != "" {
		log.Println("authorizer: detectado formato V2 REQUEST (routeArn)")
		return handleAPIGatewayV2RequestV2(ctx, v2)
	}
	// Tenta como REQUEST REST API v1 (methodArn)
	var restV1 events.APIGatewayCustomAuthorizerRequestTypeRequest
	if err := json.Unmarshal(rawEvent, &restV1); err == nil && restV1.MethodArn != "" {
		log.Printf("authorizer: detectado formato REST v1 REQUEST (methodArn: %s)", restV1.MethodArn)
		return handleAPIGatewayV1RequestTypeRequest(ctx, restV1)
	}
	// Tenta como V1 SIMPLE / token
	var v1 events.APIGatewayV2CustomAuthorizerV1Request
	if err := json.Unmarshal(rawEvent, &v1); err == nil && v1.Type != "" {
		log.Printf("authorizer: detectado formato V1 SIMPLE (type: %s)", v1.Type)
		return handleAPIGatewayV2Request(ctx, v1)
	}
	// Fallback: negar sempre. Se o evento tiver methodArn (REST v1), retornar Deny no formato correto.
	var fallback map[string]interface{}
	if err := json.Unmarshal(rawEvent, &fallback); err == nil {
		if arn, _ := fallback["methodArn"].(string); arn != "" {
			log.Printf("authorizer: deny - fallback REST v1 (methodArn encontrado: %s)", arn)
			return denyRESTV1FromMethodArn(arn), nil
		}
		log.Printf("authorizer: fallback - chaves do evento: %v", getMapKeys(fallback))
	}
	log.Println("authorizer: deny - fallback (evento desconhecido)")
	return events.APIGatewayV2CustomAuthorizerSimpleResponse{IsAuthorized: false}, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func getMapKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func main() {
	lambda.Start(handler)
}
