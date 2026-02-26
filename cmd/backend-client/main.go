// Cliente do microserviço backend. Chama o backend e exibe a resposta.
// Uso: go run . [URL]
//      go run .              -> http://localhost:8081
//      go run . http://localhost:8081
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"
)

const defaultBackendURL = "http://localhost:8081"

func main() {
	url := defaultBackendURL
	if len(os.Args) > 1 {
		url = os.Args[1]
	}

	fmt.Printf("Chamando backend: %s\n", url)
	start := time.Now()
	resp, err := http.Get(url)
	elapsed := time.Since(start)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Erro: %v\n", err)
		os.Exit(1)
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(resp.Body)
	fmt.Printf("Status: %d | Tempo: %v\n", resp.StatusCode, elapsed)
	fmt.Println("Resposta (raw):", string(body))

	var m map[string]interface{}
	if json.Unmarshal(body, &m) == nil {
		fmt.Println("Resposta (formatada):")
		for k, v := range m {
			fmt.Printf("  %s: %v\n", k, v)
		}
	}
}
