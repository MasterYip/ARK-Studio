// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"sync"

	"arkstudio/go/internal/compat/pyjson"
)

func (c *Catalog) getRemote(id string) (discovery, bool) {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	if c.remote == nil {
		return discovery{}, false
	}
	d, ok := c.remote[id]
	return d, ok
}

func (c *Catalog) setRemote(id string, d discovery) {
	c.stateMu.Lock()
	if c.remote == nil {
		c.remote = map[string]discovery{}
	}
	c.remote[id] = d
	c.stateMu.Unlock()
}

func (c *Catalog) getAntigravityListed() string {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.antigravityListed
}

func (c *Catalog) setAntigravityRemote(d discovery, listed string) {
	c.stateMu.Lock()
	if c.remote == nil {
		c.remote = map[string]discovery{}
	}
	c.remote[AntigravityID] = d
	c.antigravityListed = listed
	c.stateMu.Unlock()
}

func (c *Catalog) probeAll(presets []*pyjson.Object) []*pyjson.Object {
	providers := make([]*pyjson.Object, len(presets))
	if len(presets) <= 1 {
		for i, p := range presets {
			providers[i] = c.probeOne(p)
		}
		return providers
	}
	var wg sync.WaitGroup
	wg.Add(len(presets))
	for i, p := range presets {
		go func(idx int, preset *pyjson.Object) {
			defer wg.Done()
			providers[idx] = c.probeOne(preset)
		}(i, p)
	}
	wg.Wait()
	return providers
}
