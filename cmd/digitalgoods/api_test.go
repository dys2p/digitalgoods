package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/dys2p/digitalgoods"
	"github.com/dys2p/digitalgoods/db"
)

var (
	dbDir, _ = os.MkdirTemp("", "digitalgoods-api-test-")
	today    = time.Now().Format("2006-01-02")

	apiHost    = "http://127.0.0.1:9004"
	username   = "demo_user"
	keypair, _ = base64.StdEncoding.DecodeString("4Fv7FdH92L0iO8jEbI6fvDyP9Yk6TcEXhZ77cEV2ljL7ope1S3TSy75kaZKoK0qlb3JsDoiYTGTgAfohGQpPOg==") // ed25519 keypair, base64-encoded
	pubkey, _  = base64.StdEncoding.DecodeString("+6KXtUt00su+ZGmSqCtKpW9ybA6ImExk4AH6IRkKTzo=")                                             // can also be derived from keypair

	otherKeypair, _ = base64.StdEncoding.DecodeString("hIyY05h7WvrPsuS9hSUk9Ng3Um9LXdV4UKTe6NXrUwo6AA0BdhzDYswNCEsNwe5nm9qpb/On/vzVanlpH8Jv7w==")
)

func TestDemoAPI(t *testing.T) {
	shop := &Shop{
		APIUsers: map[string]digitalgoods.User{
			username: {
				Pubkey:   pubkey,
				Products: map[string]int{"my_product": 1200},
			},
		},
	}
	handler := shop.MakeAPIHandler()

	var tests = []struct {
		username      string
		keypair       ed25519.PrivateKey
		requestMethod string
		requestPath   string
		wantStatus    int
		wantBody      string
	}{
		{"other_username", keypair, "GET", "/v1/demo/balance", http.StatusUnauthorized, "X-Signature could not be verified"}, // wrong username
		{username, otherKeypair, "GET", "/v1/demo/balance", http.StatusUnauthorized, "X-Signature could not be verified"},    // wrong key
		{username, keypair, "GET", "/v1/demo/balance", http.StatusOK, "4200"},
		{username, keypair, "GET", "/v1/demo/history", http.StatusOK, `[{"date":"2026-11-01","nonce":"1","product":"my_product","price":1200},{"date":"2026-11-28","nonce":"2","product":"my_product","price":1200},{"date":"2026-11-28","nonce":"3","product":"my_product","price":1200}]`},
		{username, keypair, "POST", "/v1/demo/order/no-product/foo", http.StatusNotFound, "product not found"},
		{username, keypair, "POST", "/v1/demo/order/my_product/1", http.StatusConflict, "nonce already used, but payload has since been removed"},
		{username, keypair, "POST", "/v1/demo/order/my_product/2", http.StatusOK, "34CD-56EF-78GH-12AB"},
		{username, keypair, "POST", "/v1/demo/order/my_product/3", http.StatusOK, "56EF-78GH-12AB-34CD"},
		{username, keypair, "POST", "/v1/demo/order/my_product/4", http.StatusOK, "78GH-12AB-34CD-56EF"}, // unknown nonce
	}

	for i, test := range tests {
		request, err := makeRequest(test.username, test.keypair, test.requestMethod, apiHost, test.requestPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.RequestURI = test.requestPath // test calls handler directly, so we have to set RequestURI manually

		recorder := httptest.NewRecorder()
		handler(recorder, request)
		body, _ := io.ReadAll(recorder.Result().Body)
		if gotStatus := recorder.Result().StatusCode; gotStatus != test.wantStatus {
			t.Fatalf("[test %d] got status %d, want %d [%s]", i, gotStatus, test.wantStatus, string(body))
		}
		if gotBody := string(body); gotBody != test.wantBody {
			t.Fatalf("[test %d] got body %s, want %s", i, gotBody, test.wantBody)
		}
	}
}

func TestLiveAPI(t *testing.T) {
	database, err := db.OpenDB(dbDir + "/live.sqlite3")
	if err != nil {
		t.Fatal(err)
	}
	database.AddToStock("my_product", "ABCD-0001")
	database.AddToStock("my_product", "ABCD-0002")
	database.AddToStock("my_product", "ABCD-0003")
	database.AddToStock("my_product", "ABCD-0004")
	database.APIInsertBalance("demo_user", 4200)
	database.APIInsertBalance("other", 4200)

	shop := &Shop{
		APIUsers: map[string]digitalgoods.User{
			username: {
				Pubkey: pubkey,
				Products: map[string]int{
					"my_product": 1200,
					"other_prod": 9600,
				},
			},
		},
		Database: database,
	}
	handler := shop.MakeAPIHandler()

	var tests = []struct {
		username      string
		keypair       ed25519.PrivateKey
		requestMethod string
		requestPath   string
		wantStatus    int
		wantBody      string
	}{
		{"unknown", keypair, "GET", "/v1/live/balance", http.StatusUnauthorized, "X-Signature could not be verified"},     // unknown user
		{"other", keypair, "GET", "/v1/live/balance", http.StatusUnauthorized, "X-Signature could not be verified"},       // wrong key
		{username, otherKeypair, "GET", "/v1/live/balance", http.StatusUnauthorized, "X-Signature could not be verified"}, // wrong key
		{username, keypair, "GET", "/v1/live/balance", http.StatusOK, "4200"},
		{username, keypair, "GET", "/v1/live/history", http.StatusOK, "[]"},
		{username, keypair, "POST", "/v1/live/order/unknown_pr/1", http.StatusNotFound, "product not found or not enabled"},
		{username, keypair, "POST", "/v1/live/order/my_product/1", http.StatusOK, "ABCD-0001"},
		{username, keypair, "POST", "/v1/live/order/my_product/1", http.StatusOK, "ABCD-0001"}, // reuse nonce
		{username, keypair, "POST", "/v1/live/order/other_prod/1", http.StatusConflict, ""},    // reuse nonce, but with wrong product
		{username, keypair, "GET", "/v1/live/balance", http.StatusOK, "3000"},
		{username, keypair, "POST", "/v1/live/order/my_product/2", http.StatusOK, "ABCD-0002"},
		{username, keypair, "POST", "/v1/live/order/my_product/3", http.StatusOK, "ABCD-0003"},
		{username, keypair, "GET", "/v1/live/balance", http.StatusOK, "600"},
		{username, keypair, "POST", "/v1/live/order/my_product/4", http.StatusPaymentRequired, ""},
		{username, keypair, "GET", "/v1/live/balance", http.StatusOK, "600"},
		{username, keypair, "GET", "/v1/live/history", http.StatusOK, `[{"date":"` + today + `","nonce":"1","product":"my_product","price":1200},{"date":"` + today + `","nonce":"2","product":"my_product","price":1200},{"date":"` + today + `","nonce":"3","product":"my_product","price":1200}]`},
	}

	for i, test := range tests {
		request, err := makeRequest(test.username, test.keypair, test.requestMethod, apiHost, test.requestPath, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.RequestURI = test.requestPath // test calls handler directly, so we have to set RequestURI manually

		recorder := httptest.NewRecorder()
		handler(recorder, request)
		if gotStatus := recorder.Result().StatusCode; gotStatus != test.wantStatus {
			t.Fatalf("[test %d] got status %d, want %d", i, gotStatus, test.wantStatus)
		}
		body, _ := io.ReadAll(recorder.Result().Body)
		if gotBody := string(body); gotBody != test.wantBody {
			t.Fatalf("[test %d] got body %s, want %s", i, gotBody, test.wantBody)
		}
	}
}

func makeRequest(username string, priv ed25519.PrivateKey, method, host, path string, body []byte) (*http.Request, error) {
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	var sigdata bytes.Buffer
	sigdata.WriteString(timestamp)
	sigdata.WriteString("\n")
	sigdata.WriteString(method)
	sigdata.WriteString("\n")
	sigdata.WriteString(path)
	sigdata.WriteString("\n")
	sigdata.Write(body)
	sig, err := ed25519.PrivateKey(priv).Sign(nil, sigdata.Bytes(), &ed25519.Options{})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(method, host+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Add("X-User", username)
	req.Header.Add("X-Timestamp", timestamp)
	req.Header.Add("X-Signature", base64.StdEncoding.EncodeToString(sig))
	return req, nil
}
