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
