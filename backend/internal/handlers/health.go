package handlers

import (
	"encoding/json"
	"log"
	"net/http"
)

func HealthCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	body := map[string]string{
		"status":  "ok",
		"service": "devtrack-backend",
	}
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("health: encode response: %v", err)
	}

}
