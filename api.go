package digitalgoods

import (
	"crypto/ed25519"
)

type User struct {
	Products map[string]int // stock_id => price, ignore catalog
	Pubkey   ed25519.PublicKey
}
