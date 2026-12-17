// SPDX-License-Identifier: GPL-2.0-or-later

// Package keychain stores server credentials in the OS keychain
// (service "quaver", account "<username>@<url>").
package keychain

import (
	"errors"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"
)

// Service is the keychain service name.
const Service = "quaver"

// ErrNotFound is returned when no credential is stored.
var ErrNotFound = errors.New("no credential in keychain")

// Kind of secret.
const (
	KindPassword = "password"
	KindAPIKey   = "apikey"
)

// Secret is a stored credential.
type Secret struct {
	Kind  string // password | apikey
	Value string
}

// Store is a credential store.
type Store interface {
	Get(account string) (Secret, error)
	Set(account string, s Secret) error
	Delete(account string) error
}

// Account builds the keychain account name.
func Account(username, url string) string {
	return username + "@" + strings.TrimRight(url, "/")
}

func encode(s Secret) string { return s.Kind + ":" + s.Value }

func decode(v string) Secret {
	k, val, ok := strings.Cut(v, ":")
	if !ok || (k != KindPassword && k != KindAPIKey) {
		return Secret{Kind: KindPassword, Value: v}
	}
	return Secret{Kind: k, Value: val}
}

// OS is the operating system keychain.
type OS struct{}

// Get reads a credential.
func (OS) Get(account string) (Secret, error) {
	v, err := keyring.Get(Service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return Secret{}, ErrNotFound
	}
	if err != nil {
		return Secret{}, err
	}
	return decode(v), nil
}

// Set stores a credential.
func (OS) Set(account string, s Secret) error { return keyring.Set(Service, account, encode(s)) }

// Delete removes a credential.
func (OS) Delete(account string) error {
	err := keyring.Delete(Service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// Memory is an in-memory store for tests.
type Memory struct {
	mu sync.Mutex
	m  map[string]string
	// times are when each was changed (Auto.Changed)
	times map[string]change
}

// Get reads a credential.
func (m *Memory) Get(account string) (Secret, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.m[account]
	if !ok {
		return Secret{}, ErrNotFound
	}
	return decode(v), nil
}

// Set stores a credential.
func (m *Memory) Set(account string, s Secret) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil {
		m.m = map[string]string{}
	}
	m.m[account] = encode(s)
	return nil
}

// Delete removes a credential.
func (m *Memory) Delete(account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.m, account)
	return nil
}
