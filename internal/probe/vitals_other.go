//go:build !linux

package probe

import "github.com/hossein8360/vigir/internal/model"

// VitalsCollector provides a no-op host vitals sampler on non-Linux hosts.
type VitalsCollector struct{}

// Sample returns zeroed host vitals on non-Linux platforms.
func (v *VitalsCollector) Sample() model.ProbeVitals {
	return model.ProbeVitals{}
}
