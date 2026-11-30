# API

The API is available for approved business customers only.

* Host: `https://api.digitalgoods.proxystore.de`
* `GET /v1/demo/balance`
* `GET /v1/demo/history`
* `POST /v1/demo/order/{product}/{nonce}`

Each request must have these HTTP headers:

* `X-User`: your username
* `X-Timestamp`: the current unix timestamp in seconds, e. g. `1796043860`
  * requests with timestamp older than 300 seconds are rejected
* `X-Signature`: base64 encoded ed25519 signature of `timestamp + "\n" + method + "\n" + path + "\n" + body` (separated with newline), e. g. `1796043860\nGET\n/v1/demo/balance\n`
  * use base64 "standard" encoding (not "URL encoding")
  * we must add your public ed25519 to our server before
  * request body is always empty at the moment, but might be used in the future
  * see `cmd/digitalgoods/api_test.go` for a Go implementation
