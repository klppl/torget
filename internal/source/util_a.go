package source

import "github.com/klppl/torget/internal/model"

// unknownIfNil returns *p, or model.Unknown when the field was absent or null.
func unknownIfNil(p *int) int {
	if p == nil {
		return model.Unknown
	}
	return *p
}
