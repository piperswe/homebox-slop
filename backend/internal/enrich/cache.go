package enrich

import "github.com/sysadminsmedia/homebox/backend/internal/enrich/spec"

// CachedFile is the reusable part of a file finding.
type CachedFile = spec.CachedFile

// ProductFindings records the reusable results of one file stage.
type ProductFindings = spec.ProductFindings

// IdentityKey returns a cache key only for an exact product.
func IdentityKey(id Identity) (string, bool) { return spec.IdentityKey(id) }
