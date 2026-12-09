package digitalgoods

import (
	"crypto/ed25519"
	"errors"
)

var (
	ErrLowBalance    = errors.New("low balance")
	ErrNonceMismatch = errors.New("nonce has already been used, but for a different product")
)

type User struct {
	Products map[string]int // stock_id => price, ignore catalog
	Pubkey   ed25519.PublicKey
}

// for API
type HistoryItem struct {
	Date    string `json:"date"`    // YYYY-MM-DD
	Nonce   string `json:"nonce"`   // must be unique for all oders (not just for variant)
	Product string `json:"product"` // stock id
	Price   int    `json:"price"`   // Euro cents
}
