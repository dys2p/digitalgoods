package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/dys2p/digitalgoods"
)

var (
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
		{username, keypair, "GET", "/v1/demo/history", http.StatusOK, `[{"date":"2026-11-01","nonce":"1","variant":"my_product","payload":"redacted"},{"date":"2026-11-28","nonce":"2","variant":"my_product","payload":"34CD-56EF-78GH-12AB"},{"date":"2026-11-28","nonce":"3","variant":"my_product","payload":"56EF-78GH-12AB-34CD"}]`},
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
	req.Header.Add("X-User", username)
	req.Header.Add("X-Timestamp", timestamp)
	req.Header.Add("X-Signature", base64.StdEncoding.EncodeToString(sig))
	return req, nil
}
