# API

The API is available for approved business customers only.

* Host: `https://api.digitalgoods.proxystore.de`
* `GET /v1/demo/balance`
  * returns the balance of your account in Euro cents as an integer, e. g. `4200`
* `GET /v1/demo/history`
  * returns a JSON array of objects, e. g.: `[{"date":"yyyy-mm-dd","nonce":"nonce-used","variant":"mullvad6","payload":"12AB-34CD-56EF-78GH"}, ...]`
  * delivered voucher codes (`payload`) are redacted after 72 hours
* `POST /v1/demo/order/{product}/{nonce}`
  * returns the voucher code as a string, e. g. `12AB-34CD-56EF-78GH`
  * new nonce purchases a new voucher code
  * re-use nonce within 72 hours returns the old voucher code which had already been delivered
  * re-use nonce after 72 hours returns HTTP status 409 ("conflict")
  * re-use nonce with other product returns HTTP status 409 ("conflict")

Each request must have these HTTP headers:

* `X-User`: your username
* `X-Timestamp`: the current unix timestamp in seconds, e. g. `1796043860`
  * requests with timestamp older than 300 seconds are rejected
* `X-Signature`: base64 encoded ed25519 signature of `timestamp + "\n" + method + "\n" + path + "\n" + body` (separated with newline), e. g. `1796043860\nGET\n/v1/demo/balance\n`
  * use base64 "standard" encoding (not "URL encoding")
  * we must add your public ed25519 to our server before
  * request body is always empty at the moment, but might be used in the future
  * see `cmd/digitalgoods/api_test.go` for a Go implementation
