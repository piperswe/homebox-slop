package catalog

const bundledRegulatorSource = "https://www.epa.gov/automotive-trends/explore-automotive-trends-data"

type divisionCarline struct {
	division string
	carline  string
}

var consumerNames2024US = map[divisionCarline]string{
	// https://www.fueleconomy.gov/feg/noframes/47288.shtml
	{"AM", "DB12 V8"}: "Aston Martin",
	// https://www.fueleconomy.gov/feg/noframes/47569.shtml
	{"MBX", "AMG C 43 4MATIC"}: "Mercedes-Benz",
	// https://dis.epa.gov/otaqpub/display_file.jsp?docid=58152&flag=1
	{"Manufacturing Plant", "VF 8 Eco"}:  "VinFast",
	{"Manufacturing Plant", "VF 8 Plus"}: "VinFast",
	{"Manufacturing Plant", "VF 9 Eco"}:  "VinFast",
	{"Manufacturing Plant", "VF 9 Plus"}: "VinFast",
}

// projectBundledIdentities applies reviewed display names after the original
// release has been validated and hashed. Operator catalogs are loaded as supplied.
func (c *Catalog) projectBundledIdentities() {
	positions := make(map[string]int, len(c.identities))
	projected := make([]catalogIdentity, 0, len(c.identities))
	for _, entry := range c.identities {
		if entry.Kind == "automobile" && entry.Market == "US" && entry.Year == 2024 &&
			entry.Basis == "regulator" && entry.SourceURL == bundledRegulatorSource {
			if consumer := consumerNames2024US[divisionCarline{entry.Make, entry.Model}]; consumer != "" {
				entry.legacyMake = entry.Make
				entry.Make = consumer
			}
		}
		key := entry.sortKey()
		if index, duplicate := positions[key]; duplicate {
			if projected[index].legacyMake == "" {
				projected[index].legacyMake = entry.legacyMake
			}
			continue
		}
		positions[key] = len(projected)
		projected = append(projected, entry)
	}
	c.identities = projected
	c.sortIdentities()
}
