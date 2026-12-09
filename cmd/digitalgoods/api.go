package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json/v2"
	"fmt"
	"io"
	"log"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/dys2p/digitalgoods"
	"github.com/dys2p/eco/ntfysh"
)

func (s *Shop) MakeAPIHandler() http.HandlerFunc {
	log.Printf("api users: %v", slices.Sorted(maps.Keys(s.APIUsers)))

	var mux = http.NewServeMux()
	mux.HandleFunc("GET  /v1/demo/balance", s.DemoBalance)
	mux.HandleFunc("GET  /v1/demo/history", s.DemoHistory)
	mux.HandleFunc("POST /v1/demo/order/{product}/{nonce}", s.DemoOrder)
	mux.HandleFunc("GET  /v1/live/balance", s.LiveBalance)
	mux.HandleFunc("GET  /v1/live/history", s.LiveHistory)
	mux.HandleFunc("POST /v1/live/order/{product}/{nonce}", s.LiveOrder)

	return func(w http.ResponseWriter, r *http.Request) {
		if r.RequestURI == "" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte("RequestURI empty, maybe running in test mode?"))
			return
		}

		username := r.Header.Get("X-User")
		if len(username) == 0 || len(username) > 64 {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("X-User header missing or too long"))
			return
		}

		var tsHeader = r.Header.Get("X-Timestamp")
		if len(tsHeader) != 10 {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("X-Timestamp header must be 10 characters long"))
			return
		}

		ts, err := strconv.ParseInt(tsHeader, 10, 64)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte("X-Timestamp header must be a number"))
			return
		}

		var sigHeader = r.Header.Get("X-Signature")
		if len(sigHeader) != 88 { // 64 bytes base64
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("X-Signature header must be base64-encoded and 88 characters long"))
			return
		}

		sig, err := base64.StdEncoding.DecodeString(sigHeader)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte("X-Signature header base64 could not be decoded"))
			return
		}
		if len(sig) != 64 {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte("X-Signature has wrong size after base64 decoding"))
			return
		}

		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}

		user, ok := s.APIUsers[username]
		if !ok || len(user.Pubkey) != 32 { // public key must be 32 bytes
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("X-Signature could not be verified")) // same error as below, don't leak if username exists
			return
		}

		// use r.RequestURI (raw line sent by client)
		if !ed25519.Verify(user.Pubkey, []byte(tsHeader+"\n"+r.Method+"\n"+r.RequestURI+"\n"+string(body)), sig) {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("X-Signature could not be verified"))
			return
		}

		if ts+300 < time.Now().Unix() {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte("X-Timestamp is too old"))
			return
		}

		r.Body = io.NopCloser(bytes.NewReader(body))
		mux.ServeHTTP(w, r)
	}
}

var demoHistory = []struct {
	date    string
	nonce   string
	product string
	price   int
	payload string
}{
	{
		date:    "2026-11-01",
		nonce:   "1",
		product: "my_product",
		price:   1200,
		payload: "redacted",
	},
	{
		date:    "2026-11-28",
		nonce:   "2",
		product: "my_product",
		price:   1200,
		payload: "34CD-56EF-78GH-12AB",
	},
	{
		date:    "2026-11-28",
		nonce:   "3",
		product: "my_product",
		price:   1200,
		payload: "56EF-78GH-12AB-34CD",
	},
}

func (s *Shop) DemoBalance(w http.ResponseWriter, r *http.Request) {
	w.Write([]byte("4200"))
}

func (s *Shop) DemoHistory(w http.ResponseWriter, r *http.Request) {
	var history []digitalgoods.HistoryItem
	for _, demoItem := range demoHistory {
		history = append(history, digitalgoods.HistoryItem{
			Date:    demoItem.date,
			Nonce:   demoItem.nonce,
			Product: demoItem.product,
			Price:   demoItem.price,
		})
	}
	json.MarshalWrite(w, history)
}

func (s *Shop) DemoOrder(w http.ResponseWriter, r *http.Request) {
	nonce := r.PathValue("nonce")
	product := r.PathValue("product")

	if len(nonce) == 0 || len(nonce) > 64 {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("nonce must be between 1 and 64 characters long"))
		return
	}

	user, ok := s.APIUsers[r.Header.Get("X-User")] // must be same as in middleware to prevent smuggling attacks
	if !ok {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}

	// check that product is enabled and price is positive
	price, ok := user.Products[product]
	if !ok || price <= 0 {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("product not found"))
		return
	}

	for _, item := range demoHistory {
		if item.nonce == nonce {
			if item.payload == "redacted" {
				w.WriteHeader(http.StatusConflict)
				w.Write([]byte("nonce already used, but payload has since been removed"))
				return
			} else {
				w.Write([]byte(item.payload))
				return
			}
		}
	}

	w.Write([]byte("78GH-12AB-34CD-56EF"))
}

func (s *Shop) LiveBalance(w http.ResponseWriter, r *http.Request) {
	username := r.Header.Get("X-User") // must be same as in middleware to prevent smuggling attacks
	balance, err := s.Database.APIBalance(username)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(err.Error())) // include error message
		return
	}
	fmt.Fprintf(w, "%d", balance)
}

func (s *Shop) LiveHistory(w http.ResponseWriter, r *http.Request) {
	username := r.Header.Get("X-User") // must be same as in middleware to prevent smuggling attacks
	history, err := s.Database.APIHistory(username)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(err.Error())) // include error message
		return
	}
	err = json.MarshalWrite(w, history)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(err.Error())) // include error message
		return
	}
}

func (s *Shop) LiveOrder(w http.ResponseWriter, r *http.Request) {
	nonce := r.PathValue("nonce")
	product := r.PathValue("product")

	if len(nonce) == 0 || len(nonce) > 64 {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte("nonce must be between 1 and 64 characters long"))
		return
	}

	username := r.Header.Get("X-User") // must be same as in middleware to prevent smuggling attacks
	user, ok := s.APIUsers[username]
	if !ok {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	// check that product is available and product price is positive
	price, ok := user.Products[product]
	if !ok || price <= 0 {
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte("product not found or not enabled"))
		return
	}

	payload, err := s.Database.APIPurchase(username, product, nonce, price)
	switch err {
	case nil:
		w.Write([]byte(payload))
	case digitalgoods.ErrLowBalance:
		w.WriteHeader(http.StatusPaymentRequired)
	case digitalgoods.ErrNonceMismatch:
		w.WriteHeader(http.StatusConflict)
	default:
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(err.Error())) // include error message
		log.Printf("digitalgoods api error: %v", err)
		ntfysh.Publish(ntfyshLog, "digitalgoods api error", err.Error()) // always log APIPurchase to us
	}
}
