// Cliente para o lab LocalStack + API Gateway (REST + WebSocket) + Lambda Authorizer + Keycloak.
// CLI com Cobra: token, run, http, ws.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	"github.com/spf13/cobra"
)

const defaultTimeout = 30 * time.Second

const (
	keycloakURL  = "http://localhost:8080"
	realm        = "lab-realm"
	clientID     = "lab-api-client"
	defaultUser  = "dev"
	defaultPass  = "dev123"
	localstackGW = "http://localhost:4566"
)

func getToken(ctx context.Context, username, password string) (string, error) {
	data := url.Values{}
	data.Set("grant_type", "password")
	data.Set("client_id", clientID)
	data.Set("username", username)
	data.Set("password", password)
	req, err := http.NewRequestWithContext(ctx, "POST", keycloakURL+"/realms/"+realm+"/protocol/openid-connect/token", strings.NewReader(data.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("keycloak %d: %s", resp.StatusCode, string(body))
	}
	var out struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", err
	}
	return out.AccessToken, nil
}

var rootCmd = &cobra.Command{
	Use:   "client",
	Short: "Cliente do lab LocalStack + API Gateway + Lambda Authorizer + Keycloak",
	Long: `Gera token Keycloak e testa a API (REST ou WebSocket).
Comandos: token (só token), run/test (token + testar REST), http (GET / com token), invalid (requisição inválida), ws (WebSocket).`,
}

var tokenCmd = &cobra.Command{
	Use:   "token",
	Short: "Gera e imprime o JWT (Keycloak)",
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), defaultTimeout)
		defer cancel()
		token, err := getToken(ctx, defaultUser, defaultPass)
		if err != nil {
			return err
		}
		fmt.Println(token)
		return nil
	},
}

var runCmd = &cobra.Command{
	Use:   "run [api-id]",
	Short: "Gera token e chama GET / (API + Lambda authorizer)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), defaultTimeout)
		defer cancel()
		apiID := args[0]
		fmt.Println("Gerando token Keycloak...")
		token, err := getToken(ctx, defaultUser, defaultPass)
		if err != nil {
			return err
		}
		fmt.Println("Token obtido. Chamando API (GET /) com Lambda authorizer...")
		base := localstackGW + "/_aws/execute-api/" + apiID + "/dev"
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		fmt.Printf("Status: %d\nBody: %s\n", resp.StatusCode, string(body))
		return nil
	},
}

var testCmd = &cobra.Command{
	Use:   "test [api-id]",
	Short: "Gera token Keycloak e testa a REST API (GET / com Lambda authorizer)",
	Long:  "Obtém JWT no Keycloak e chama GET / na API Gateway. Use para validar token + API em um comando.",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), defaultTimeout)
		defer cancel()
		apiID := args[0]
		fmt.Println("1. Gerando token Keycloak...")
		token, err := getToken(ctx, defaultUser, defaultPass)
		if err != nil {
			return err
		}
		fmt.Println("2. Token obtido. Testando REST API (GET /) com Lambda authorizer...")
		base := localstackGW + "/_aws/execute-api/" + apiID + "/dev"
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		fmt.Printf("3. Status: %d\n   Body: %s\n", resp.StatusCode, string(body))
		if resp.StatusCode == http.StatusOK {
			fmt.Println("   REST API OK.")
		}
		return nil
	},
}

var invalidCmd = &cobra.Command{
	Use:   "invalid [api-id]",
	Short: "Requisição inválida: GET / com token fake para testar negação do authorizer",
	Long:  "Chama a rota protegida GET / com Bearer inválido. Por padrão envia Authorization para o LocalStack invocar o authorizer (esperado: 403). Use --no-header para omitir o header (no LocalStack o authorizer pode ser pulado e retornar 200).",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), defaultTimeout)
		defer cancel()
		apiID := args[0]
		base := localstackGW + "/_aws/execute-api/" + apiID + "/dev"
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/", nil)
		if !invalidNoHeader {
			req.Header.Set("Authorization", "Bearer token-invalido-fake")
		}
		fmt.Println("Enviando requisição inválida (GET / sem token válido)...")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		fmt.Printf("Status: %d (esperado: 403)\nBody: %s\n", resp.StatusCode, string(body))
		return nil
	},
}

var invalidNoHeader bool

var httpCmd = &cobra.Command{
	Use:   "http [api-id]",
	Short: "GET / na API (com token Keycloak)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), defaultTimeout)
		defer cancel()
		apiID := args[0]
		token, err := getToken(ctx, defaultUser, defaultPass)
		if err != nil {
			return err
		}
		base := localstackGW + "/_aws/execute-api/" + apiID + "/dev"
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		fmt.Printf("Status: %d\nBody: %s\n", resp.StatusCode, string(body))
		return nil
	},
}

var wsCmd = &cobra.Command{
	Use:   "ws [api-id] [url-websocket]",
	Short: "Gera token e conecta no WebSocket (API Gateway V2)",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx, cancel := context.WithTimeout(cmd.Context(), defaultTimeout)
		defer cancel()
		apiID := args[0]
		wsURL := "ws://localhost:4510"
		if len(args) > 1 {
			wsURL = args[1]
		}
		fmt.Println("Gerando token Keycloak...")
		token, err := getToken(ctx, defaultUser, defaultPass)
		if err != nil {
			return err
		}
		u, _ := url.Parse(wsURL)
		q := u.Query()
		q.Set("token", token)
		u.RawQuery = q.Encode()
		fmt.Printf("Conectando WebSocket (api-id=%s): %s\n", apiID, u.String())
		dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
		// Dial com context: cancelar se ctx expirar (gorilla/websocket não aceita ctx no Dial, usamos goroutine + select)
		type result struct {
			conn *websocket.Conn
			err  error
		}
		ch := make(chan result, 1)
		go func() {
			conn, _, err := dialer.Dial(u.String(), http.Header{"Authorization": {"Bearer " + token}})
			ch <- result{conn, err}
		}()
		var conn *websocket.Conn
		select {
		case <-ctx.Done():
			return ctx.Err()
		case r := <-ch:
			if r.err != nil {
				fmt.Fprintf(os.Stderr, "Nota: WebSocket requer API Gateway V2 no LocalStack (plano pago). Para REST use: client run %s ou client test %s\n", apiID, apiID)
				return r.err
			}
			conn = r.conn
		}
		defer conn.Close()
		fmt.Println("Conectado. Enviando mensagem de teste...")
		if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"action":"ping"}`)); err != nil {
			return err
		}
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		_, msg, err := conn.ReadMessage()
		if err != nil {
			return err
		}
		fmt.Printf("Resposta: %s\n", string(msg))
		return nil
	},
}

func init() {
	invalidCmd.Flags().BoolVar(&invalidNoHeader, "no-header", false, "Omitir header Authorization (no LocalStack o authorizer pode não ser invocado)")
}

func main() {
	// Context cancelado em SIGINT (Ctrl+C) para encerrar requisições em andamento
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	rootCmd.SetContext(ctx)

	rootCmd.AddCommand(tokenCmd, runCmd, testCmd, httpCmd, invalidCmd, wsCmd)
	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}
