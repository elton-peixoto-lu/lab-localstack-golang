// Gateway API: ponto de entrada único, roteamento e proxy reverso.
// A autorização fica a cargo da Lambda authorizer (invocada no LocalStack):
// o gateway envia token/headers para a Lambda, que valida com Keycloak e retorna Allow/Deny.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const (
	authHeaderPrefix = "Bearer "
)

var (
	lambdaEndpoint   string
	lambdaAuthorizer string
	backendURL       string
	backendWSURL     string
	wsUpgrader       = websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
)

func init() {
	lambdaEndpoint = getEnv("LAMBDA_ENDPOINT", "http://localstack:4566")
	lambdaAuthorizer = getEnv("LAMBDA_AUTHORIZER_NAME", "authorizer")
	backendURL = getEnv("BACKEND_URL", "http://localhost:8081")
	backendWSURL = getEnv("BACKEND_WS_URL", "ws://backend:8081/ws")
}

func getEnv(key, defaultVal string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultVal
}

// authorizerResponse representa a resposta da Lambda authorizer (Allow/Deny).
type authorizerResponse struct {
	PrincipalID      string `json:"principalId"`
	PolicyDocument   struct {
		Statement []struct {
			Effect string `json:"Effect"`
		} `json:"Statement"`
	} `json:"policyDocument"`
}

// invokeAuthorizer chama a Lambda authorizer no LocalStack e retorna (allowed, principalID, error).
func invokeAuthorizer(ctx context.Context, eventPayload []byte) (allowed bool, principalID string, err error) {
	url := strings.TrimSuffix(lambdaEndpoint, "/") + "/2015-03-31/functions/" + lambdaAuthorizer + "/invocations"
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(eventPayload))
	if err != nil {
		return false, "", err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return false, "", err
	}
	defer resp.Body.Close()

	var authResp authorizerResponse
	if err := json.NewDecoder(resp.Body).Decode(&authResp); err != nil {
		return false, "", err
	}

	principalID = authResp.PrincipalID
	allowed = strings.EqualFold(principalID, "unauthorized") == false
	if len(authResp.PolicyDocument.Statement) > 0 {
		allowed = allowed && strings.EqualFold(authResp.PolicyDocument.Statement[0].Effect, "Allow")
	}
	return allowed, principalID, nil
}

// buildTokenEvent monta o evento TOKEN para a Lambda (HTTP).
func buildTokenEvent(authorizationToken string, methodArn string) []byte {
	event := map[string]string{
		"type":                "TOKEN",
		"authorizationToken":  authorizationToken,
		"methodArn":           methodArn,
	}
	b, _ := json.Marshal(event)
	return b
}

// buildRequestEvent monta o evento REQUEST para a Lambda (WebSocket $connect).
// authorizationToken deve ser "Bearer <jwt>" para a Lambda reconhecer.
func buildRequestEvent(r *http.Request, routeArn string, authorizationToken string) []byte {
	headers := make(map[string]string)
	headers["Authorization"] = authorizationToken
	if proto := r.Header.Get("Sec-WebSocket-Protocol"); proto != "" {
		headers["Sec-WebSocket-Protocol"] = proto
	}
	event := map[string]interface{}{
		"type":      "REQUEST",
		"methodArn": routeArn,
		"routeArn":  routeArn,
		"headers":   headers,
	}
	b, _ := json.Marshal(event)
	return b
}

// getAuthHeaderForHTTP retorna o valor do header Authorization para requisições HTTP.
func getAuthHeaderForHTTP(r *http.Request) string {
	return strings.TrimSpace(r.Header.Get("Authorization"))
}

// getTokenFromWSRequest extrai o token da requisição WebSocket (header ou query).
func getTokenFromWSRequest(r *http.Request) string {
	if h := r.Header.Get("Authorization"); h != "" {
		s := strings.TrimSpace(strings.TrimPrefix(h, authHeaderPrefix))
		if s != "" {
			return s
		}
	}
	if proto := r.Header.Get("Sec-WebSocket-Protocol"); proto != "" {
		for _, p := range strings.Split(proto, ",") {
			p = strings.TrimSpace(p)
			if len(p) > 7 && strings.EqualFold(p[:7], "bearer.") {
				return strings.TrimSpace(p[7:])
			}
		}
	}
	return r.URL.Query().Get("access_token")
}

// handleWebSocket: gateway roteia para /ws; autorização delegada à Lambda.
func handleWebSocket(w http.ResponseWriter, r *http.Request) {
	tokenOrHeader := getTokenFromWSRequest(r)
	if tokenOrHeader == "" {
		log.Printf("gateway/ws: deny - token não encontrado")
		http.Error(w, "Unauthorized: token required", http.StatusUnauthorized)
		return
	}

	// Garantir formato Bearer para o evento
	authToken := tokenOrHeader
	if !strings.HasPrefix(strings.TrimSpace(authToken), authHeaderPrefix) {
		authToken = authHeaderPrefix + strings.TrimSpace(authToken)
	}

	routeArn := "arn:aws:execute-api:us-east-1:000000000000:gateway/dev/$connect"
	eventPayload := buildRequestEvent(r, routeArn, authToken)

	ctx := r.Context()
	allowed, principalID, err := invokeAuthorizer(ctx, eventPayload)
	if err != nil {
		log.Printf("gateway/ws: authorizer error: %v", err)
		http.Error(w, "Unauthorized: authorizer unavailable", http.StatusUnauthorized)
		return
	}
	if !allowed {
		log.Printf("gateway/ws: deny - Lambda retornou Deny (principalId: %s)", principalID)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	log.Printf("gateway/ws: allow - principalId: %s", principalID)

	clientConn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("gateway/ws: upgrade error: %v", err)
		return
	}
	defer clientConn.Close()

	dialCtx, dialCancel := context.WithTimeout(ctx, 10*time.Second)
	defer dialCancel()
	backendConn, _, err := websocket.DefaultDialer.DialContext(dialCtx, backendWSURL, nil)
	if err != nil {
		log.Printf("gateway/ws: dial backend %s: %v", backendWSURL, err)
		clientConn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseInternalServerErr, "backend unavailable"))
		return
	}
	defer backendConn.Close()

	go func() {
		for {
			mt, data, err := backendConn.ReadMessage()
			if err != nil {
				return
			}
			if err := clientConn.WriteMessage(mt, data); err != nil {
				return
			}
		}
	}()

	for {
		mt, data, err := clientConn.ReadMessage()
		if err != nil {
			return
		}
		if err := backendConn.WriteMessage(mt, data); err != nil {
			return
		}
	}
}

// handleRequest: gateway roteia HTTP; autorização delegada à Lambda.
func handleRequest(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		http.Error(w, "Use path /ws for WebSocket", http.StatusBadRequest)
		return
	}

	authHeader := getAuthHeaderForHTTP(r)
	if authHeader == "" {
		log.Printf("gateway: deny - missing Authorization header")
		http.Error(w, "Unauthorized: missing Authorization header", http.StatusUnauthorized)
		return
	}

	methodArn := "arn:aws:execute-api:us-east-1:000000000000:gateway/dev/GET" + r.URL.Path
	if methodArn == "" {
		methodArn = "arn:aws:execute-api:us-east-1:000000000000:gateway/dev/GET/"
	}
	eventPayload := buildTokenEvent(authHeader, methodArn)

	ctx := r.Context()
	allowed, principalID, err := invokeAuthorizer(ctx, eventPayload)
	if err != nil {
		log.Printf("gateway: authorizer error: %v", err)
		http.Error(w, "Unauthorized: authorizer unavailable", http.StatusUnauthorized)
		return
	}
	if !allowed {
		log.Printf("gateway: deny - Lambda retornou Deny (principalId: %s)", principalID)
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}

	log.Printf("gateway: allow - principalId: %s", principalID)

	backendReq, err := http.NewRequestWithContext(ctx, r.Method, backendURL+r.URL.Path, r.Body)
	if err != nil {
		log.Printf("gateway: error creating backend request: %v", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	for k, v := range r.Header {
		if strings.ToLower(k) != "host" {
			backendReq.Header[k] = v
		}
	}
	backendReq.Header.Set("X-Authenticated-User", principalID)

	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(backendReq)
	if err != nil {
		log.Printf("gateway: error calling backend: %v", err)
		http.Error(w, "Internal Server Error: backend unavailable", http.StatusInternalServerError)
		return
	}
	defer resp.Body.Close()

	for k, v := range resp.Header {
		w.Header()[k] = v
	}
	w.WriteHeader(resp.StatusCode)
	if resp.Body != nil {
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				w.Write(buf[:n])
			}
			if err != nil {
				break
			}
		}
	}
}

func main() {
	port := getEnv("PORT", "8090")
	log.Printf("=== Gateway API (ponto de entrada, roteamento, proxy) ===")
	log.Printf("Autorização: Lambda authorizer em %s (função: %s)", lambdaEndpoint, lambdaAuthorizer)
	log.Printf("Backend HTTP: %s | WebSocket: %s", backendURL, backendWSURL)
	log.Printf("Listening on :%s", port)
	log.Printf("  HTTP:      GET / (Authorization: Bearer <token>)")
	log.Printf("  WebSocket: GET /ws (token em Authorization, Sec-WebSocket-Protocol ou ?access_token=)")

	http.HandleFunc("/ws", handleWebSocket)
	http.HandleFunc("/", handleRequest)
	log.Fatal(http.ListenAndServe(":"+port, nil))
}
