//go:build cgo && !legacycoin_experimental_pure_yespower

package pow

import (
	"github.com/forks-ecosystem/legacycore-miner/internal/chainhash"
	"github.com/forks-ecosystem/legacycore-miner/internal/wire"
)

func (p *PooledYespower) HashHeader(header wire.BlockHeader) (chainhash.Hash, error) {
	_ = p.scratch
	return p.hasher.HashHeader(header)
}

func (p *PooledYespower) HashHeaderRaw(data []byte) (chainhash.Hash, error) {
	_ = p.scratch
	return p.hasher.HashHeaderRaw(data)
}
