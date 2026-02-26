// Microserviço backend: registra cada conexão/requisição e responde com JSON.
// Suporta HTTP e WebSocket (/ws).
// Uso: go run .   (sobe na porta 8081)
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/gorilla/websocket"
)

const defaultPort = "8081"

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}
	addr := ":" + port

	http.HandleFunc("/", handleRoot)
	http.HandleFunc("/health", handleHealth)
	http.HandleFunc("/ws", handleWebSocket)

	log.Printf("[BACKEND] Servidor iniciado em http://localhost%s", addr)
	log.Printf("[BACKEND] Endpoints: GET / , GET /health , GET /ws (WebSocket)")
	if err := http.ListenAndServe(addr, nil); err != nil {
		log.Fatal(err)
	}
}

func handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[WS] upgrade error: %v", err)
		return
	}
	defer conn.Close()

	remote := r.RemoteAddr
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		remote = xff
	}
	log.Printf("[WS] nova conexão | Remote: %s", remote)

	for {
		mt, message, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("[WS] read error: %v", err)
			}
			break
		}
		log.Printf("[WS] mensagem recebida (%d bytes)", len(message))
		if err := conn.WriteMessage(mt, message); err != nil {
			log.Printf("[WS] write error: %v", err)
			break
		}
	}
	log.Printf("[WS] conexão encerrada | Remote: %s", remote)
}

func handleRoot(w http.ResponseWriter, r *http.Request) {
	// Log da conexão/requisição
	remote := r.RemoteAddr
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		remote = xff + " (X-Forwarded-For)"
	}
	log.Printf("[CONEXAO] %s | %s %s | Remote: %s | User-Agent: %s",
		time.Now().Format("2006-01-02 15:04:05"),
		r.Method, r.URL.Path,
		remote,
		r.Header.Get("User-Agent"),
	)

	w.Header().Set("Content-Type", "application/json")
	body := map[string]interface{}{
		"message":   "Backend microservice",
		"path":     r.URL.Path,
		"method":   r.Method,
		"remote":   remote,
		"time_utc": time.Now().UTC().Format(time.RFC3339),
	}
	json.NewEncoder(w).Encode(body)
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	log.Printf("[CONEXAO] %s | GET /health | Remote: %s",
		time.Now().Format("2006-01-02 15:04:05"), r.RemoteAddr)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
}
