package services

import "github.com/sysadminsmedia/homebox/backend/internal/data/repo"

const defaultLocationGarage = "Garage"

// The starter rows live in the repository layer, which also decides whether a
// collection still holds nothing else.
func defaultLocations() []repo.EntityCreate { return repo.DefaultSeedLocations() }

func defaultTags() []repo.TagCreate { return repo.DefaultSeedTags() }
