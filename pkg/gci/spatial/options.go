package spatial

import "github.com/vsfg7/atc/pkg/gci/spatial/projections"

// options holds configuration for spatial calculations.
type options struct {
	projection projections.Projection
}

// Option configures spatial calculations.
type Option func(*options)

// Default is the map every calculation uses unless told otherwise. vsfg7.
var Default projections.Projection

// WithProjection uses the given projection for calculations. When a projection
// is provided, distance and bearing calculations use planar geometry on the
// projected coordinate system instead of spherical geometry.
//
// This improves accuracy when working with DCS World coordinates, which use
// Transverse Mercator projections internally.
func WithProjection(p projections.Projection) Option {
	return func(o *options) {
		if p != nil { // vsfg7: keep Default
			o.projection = p
		}
	}
}

// applyOptions applies all options to a new options struct.
func applyOptions(opts []Option) options {
	o := options{projection: Default} // vsfg7
	for _, opt := range opts {
		opt(&o)
	}
	return o
}
