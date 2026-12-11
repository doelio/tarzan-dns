// Package catalog holds the built-in list of European public DNS resolvers.
package catalog

import (
	_ "embed"
	"encoding/json"
)

//go:embed providers.json
var raw []byte

type Variant struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Filters   []string `json:"filters"`
	DoH       string   `json:"doh,omitempty"`
	DoTHost   string   `json:"dotHost,omitempty"`
	DoQ       string   `json:"doq,omitempty"`
	Bootstrap []string `json:"bootstrap"`
}

type Provider struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Country     string    `json:"country"`
	CC          string    `json:"cc"`
	Website     string    `json:"website"`
	Logging     string    `json:"logging"`
	Caveat      string    `json:"caveat,omitempty"`
	CaveatShort string    `json:"caveatShort,omitempty"`
	Variants    []Variant `json:"variants"`
}

// All returns the catalog. It panics if the embedded JSON is malformed,
// which a test catches at build time.
func All() []Provider {
	var p []Provider
	if err := json.Unmarshal(raw, &p); err != nil {
		panic("catalog: " + err.Error())
	}
	return p
}

// Find resolves a "provider:variant" key.
func Find(key string) (Provider, Variant, bool) {
	for _, p := range All() {
		for _, v := range p.Variants {
			if p.ID+":"+v.ID == key {
				return p, v, true
			}
		}
	}
	return Provider{}, Variant{}, false
}

//go:embed oblivious.json
var rawOblivious []byte

// Relay passes sealed Oblivious DoH queries on to a resolver.
type Relay struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Where     string   `json:"where"`
	CC        string   `json:"cc"`
	URL       string   `json:"url"`
	Bootstrap []string `json:"bootstrap"`
}

// Target is a resolver reached through a relay.
type Target struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	CC        string   `json:"cc"`
	ODoH      string   `json:"odoh"`
	Bootstrap []string `json:"bootstrap"`
}

// Oblivious returns the relays and the resolvers behind them, taken from the
// DNSCrypt project's public lists (December 2026). No relay is run by the
// operator of a resolver it is paired with here.
func Oblivious() (relays []Relay, targets []Target) {
	var o struct {
		Relays  []Relay  `json:"relays"`
		Targets []Target `json:"targets"`
	}
	if err := json.Unmarshal(rawOblivious, &o); err != nil {
		panic("catalog: " + err.Error())
	}
	return o.Relays, o.Targets
}
