package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gorilla/mux"
	"github.com/joho/godotenv"
)

func main() {
	if err := godotenv.Load(); err != nil {
		log.Fatalf("Error loading .env file explicitly: %v", err)
	}

	if err := os.MkdirAll(storageDir, os.ModePerm); err != nil {
		log.Fatalf("Critical Error attempting setup allocation for storage directory folder: %v", err)
	}

	apiKey := os.Getenv("API_KEY")
	if apiKey == "" {
		log.Fatal("API_KEY environment variable is not set")
	}
	expectedAPIKey = "Bearer " + apiKey

	initDB() 

	app := mux.NewRouter()
	app.Use(loggingMiddleware) 
    
	app.HandleFunc("/", homeRouteHandler).Methods("GET")
	app.HandleFunc("/health", healthCheckhandler).Methods("GET")
	app.HandleFunc("/file/{id}", getFileHandler).Methods("GET")
	
	protected := app.PathPrefix("/").Subrouter()
	protected.Use(apiKeyMiddleware) 
	protected.HandleFunc("/upload", uploadFileHandler).Methods("POST")

	srv := &http.Server{
		Addr:              ":8080",
		Handler:           app,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       65 * time.Second,
		WriteTimeout:      0,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	shutdownChan := make(chan os.Signal, 1)
	signal.Notify(shutdownChan, os.Interrupt, syscall.SIGTERM)

	go func() {
		fmt.Println("Server starting / running on port: 8080")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Server failed: %s", err)
		}
	}()

	<-shutdownChan
	fmt.Println("\nWaiting for active file transfers to finish before shutting down...")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("Server forced to shutdown: %s", err)
	}

	fmt.Println("Closing active connection pools securely...")
	if err := db.Close(); err != nil {
		log.Fatalf("Error closing database: %v", err)
	}

	fmt.Println("Server exited cleanly.")
}