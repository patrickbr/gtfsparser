// Copyright 2023 Patrick Brosi
// Authors: info@patrickbrosi.de
//
// Use of this source code is governed by a GPL v2
// license that can be found in the LICENSE file

package gtfs

import (
	"strings"
	"sync"
)

var (
	headsignIndex  = []*string{nil}      // 0 = no headsign
	headsignReverse = map[string]uint32{}
	headsignMu     sync.RWMutex
)

func internHeadsign(s string) uint32 {
	headsignMu.RLock()
	idx, ok := headsignReverse[s]
	headsignMu.RUnlock()

	if ok {
		return idx
	}

	headsignMu.Lock()
	defer headsignMu.Unlock()
	if idx, ok = headsignReverse[s]; ok {
		return idx
	}

	s = strings.Clone(s)
	idx = uint32(len(headsignIndex))
	headsignIndex = append(headsignIndex, &s)
	headsignReverse[s] = idx

	return idx
}

func getHeadsign(idx uint32) *string {
	headsignMu.RLock()
	p := headsignIndex[idx]
	headsignMu.RUnlock()
	return p
}
