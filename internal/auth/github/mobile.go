package github

import (
	"context"
	"encoding/json"

	"github.com/lifei6671/github-downloader/internal/network"
)

type VaultOp string

const (
	VaultLoad   VaultOp = "load"
	VaultSave   VaultOp = "save"
	VaultRemove VaultOp = "remove"
)

type MobileVault func(VaultOp, string, []byte) ([]byte, error)

func (v MobileVault) load(key string) (Pair, error) {
	b, err := v(VaultLoad, key, nil)
	if err != nil {
		return Pair{}, ErrStorage
	}
	var p Pair
	if json.Unmarshal(b, &p) != nil {
		return Pair{}, ErrToken
	}
	return p, nil
}
func (v MobileVault) save(key string, p Pair) error {
	b, err := json.Marshal(p)
	if err == nil {
		_, err = v(VaultSave, key, b)
	}
	if err != nil {
		return ErrStorage
	}
	return nil
}
func (v MobileVault) remove(key string) error { _, err := v(VaultRemove, key, nil); return err }
func NewMobile(ctx context.Context, db settings, n *network.AccountTransport, v MobileVault) *Service {
	return newService(ctx, desktopConfig(), db, v, n)
}
