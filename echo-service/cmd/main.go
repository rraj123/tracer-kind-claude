package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"

	"github.com/raj/echo-service/internal/handler"
)

func main() {
	addr := flag.String("addr", ":8080", "address to listen on")
	flag.Parse()

	mux := http.NewServeMux()
	mux.HandleFunc("/", handler.Echo)

	fmt.Printf("echo-service listening on %s\n", *addr)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatalf("echo-service: %v", err)
	}
}
