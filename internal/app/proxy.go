package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"

	auth "github.com/lifei6671/github-downloader/internal/auth/github"
	"github.com/lifei6671/github-downloader/internal/network"
	"github.com/zalando/go-keyring"
)

const (
	proxySettingsKey = "network_proxy"
	proxyService     = "com.lifei6671.githubdownloader.proxy"
)

type ProxySettings struct {
	Endpoint              network.ProxyEndpoint
	Enabled, Authenticate bool
}

type savedProxy struct {
	ProxySettings
	Key string
}

type proxyState struct {
	vault       auth.MobileVault
	mu          sync.Mutex
	saved       savedProxy
	unavailable bool
}

func (a *App) ProxySettings() (ProxySettings, bool) {
	a.proxy.mu.Lock()
	defer a.proxy.mu.Unlock()
	return a.proxy.saved.ProxySettings, a.proxy.unavailable
}

// RestoreMobileProxy runs before account startup or any network activity.
func (a *App) RestoreMobileProxy(ctx context.Context, vault auth.MobileVault) error {
	a.proxy.vault = vault
	return a.loadProxy(ctx)
}

func (a *App) loadProxy(ctx context.Context) error {
	p := &a.proxy
	err := a.Store.Get(ctx, proxySettingsKey, &p.saved)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if p.saved.Enabled {
		login, err := p.resolve(p.saved.ProxySettings, network.ProxyLogin{})
		p.unavailable = err != nil
		a.Network.SetProxy(p.saved.Endpoint, login, p.unavailable)
	}
	return nil
}

// Empty fields reuse only the login belonging to the unchanged endpoint.
func (p *proxyState) resolve(settings ProxySettings, login network.ProxyLogin) (network.ProxyLogin, error) {
	if !settings.Authenticate {
		login = network.ProxyLogin{}
	} else if login == (network.ProxyLogin{}) {
		if settings.Endpoint != p.saved.Endpoint || p.saved.Key == emptyString {
			return login, network.ErrProxyCredentials
		}
		var raw []byte
		var err error
		if p.vault != nil {
			raw, err = p.vault(auth.VaultLoad, proxyService+p.saved.Key, nil)
		} else {
			var text string
			text, err = keyring.Get(proxyService, p.saved.Key)
			raw = []byte(text)
		}
		if err != nil || json.Unmarshal(raw, &login) != nil || login == (network.ProxyLogin{}) {
			return network.ProxyLogin{}, network.ErrProxyCredentials
		}
	}
	return login, settings.Endpoint.Validate(login)
}

func (a *App) TestProxy(ctx context.Context, settings ProxySettings, login network.ProxyLogin) error {
	a.proxy.mu.Lock()
	login, err := a.proxy.resolve(settings, login)
	a.proxy.mu.Unlock()
	if err != nil {
		return err
	}
	return a.Network.TestProxy(ctx, settings.Endpoint, login)
}

// SaveProxy persists before switching the live exit. A zero setting clears it.
func (a *App) SaveProxy(ctx context.Context, settings ProxySettings, login network.ProxyLogin) error {
	p := &a.proxy
	p.mu.Lock()
	defer p.mu.Unlock()
	old := p.saved
	next := savedProxy{ProxySettings: settings}
	reuse := settings.Authenticate && login == (network.ProxyLogin{}) && settings.Endpoint == old.Endpoint && old.Key != emptyString
	if reuse {
		next.Key = old.Key
	}
	if settings != (ProxySettings{}) && !(reuse && !settings.Enabled) {
		var err error
		login, err = p.resolve(settings, login)
		if err != nil {
			return err
		}
		if settings.Authenticate && !reuse {
			next.Key = rand.Text()
			data, err := json.Marshal(login)
			if err == nil {
				if p.vault != nil {
					_, err = p.vault(auth.VaultSave, proxyService+next.Key, data)
				} else {
					err = keyring.Set(proxyService, next.Key, string(data))
				}
			}
			if err != nil {
				return network.ErrProxyCredentials
			}
		}
	}
	if err := a.Store.Put(ctx, proxySettingsKey, next); err != nil {
		if next.Key != emptyString && next.Key != old.Key {
			return errors.Join(err, p.removeProxyLogin(next.Key))
		}
		return err
	}
	p.saved = next
	p.unavailable = false
	if settings.Enabled {
		a.Network.SetProxy(settings.Endpoint, login, false)
	} else if old.Enabled {
		a.Network.SetProxy(network.ProxyEndpoint{}, network.ProxyLogin{}, false)
		a.Wake()
	}
	if old.Key != emptyString && old.Key != next.Key {
		return p.removeProxyLogin(old.Key)
	}
	return nil
}

func (p *proxyState) removeProxyLogin(key string) error {
	if p.vault != nil {
		if _, err := p.vault(auth.VaultRemove, proxyService+key, nil); err != nil {
			return network.ErrProxyCredentials
		}
		return nil
	}
	if err := keyring.Delete(proxyService, key); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return network.ErrProxyCredentials
	}
	return nil
}
