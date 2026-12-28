package attachmentcatalog

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCatalogStorageValues(t *testing.T) {
	require.Len(t, List(), 50)
	seen := make(map[string]bool)
	for _, category := range List() {
		require.Contains(t, Groups, category.Group)
		require.NotEmpty(t, category.Label)
		require.NotEmpty(t, category.Heading)
		require.False(t, seen[category.ID], category.ID)
		seen[category.ID] = true
	}
	driver, ok := Get("driver")
	require.True(t, ok)
	require.Equal(t, "Drivers", driver.Heading)
	_, ok = Get("thumbnail")
	require.False(t, ok)
	require.Len(t, StorageValues(), 51)
	_, err := NameKey(" Ｄｒｉｖｅｒ ", "software")
	require.Error(t, err)
	key, err := NameKey(" ÉCHELLE ", "technical")
	require.NoError(t, err)
	require.Equal(t, "échelle", key)
}

func TestFileMetadataValidation(t *testing.T) {
	require.NoError(t, ValidateCommon("", "2024-02-29", "released", "01.02b"))
	require.Error(t, ValidateCommon("", "2025-02-29", "released", ""))
	name, err := Filename(`C:\fakepath\Édition_01.zip`)
	require.NoError(t, err)
	require.Equal(t, "Édition_01.zip", name)
	_, err = Filename("bad\rname")
	require.Error(t, err)
	_, err = ValidateMetadata(map[string]any{"sourceUrl": "file:///secret", "vendor": "Example"})
	require.Error(t, err)
	_, err = ValidateMetadata(map[string]any{"unrecognized": "value"})
	require.Error(t, err)
	_, err = ValidateMetadata(map[string]any{"sourceUrl": "https://example.org/drivers", "amount": 15.5})
	require.NoError(t, err)
}

func TestTargetCanonicalIdentity(t *testing.T) {
	first := Target{Platform: "PC", OS: "Windows", Architecture: "amd64", OSVersion: "11", DeviceIDs: []string{"B", "a", "A"}}
	second := Target{Platform: "pc", OS: "windows", Architecture: "x86_64", OSVersion: "11", DeviceIDs: []string{"a", "b"}}
	normalized, firstKey, err := first.Normalize()
	require.NoError(t, err)
	require.Equal(t, second, normalized)
	_, secondKey, err := second.Normalize()
	require.NoError(t, err)
	require.Equal(t, firstKey, secondKey)
	second.Architecture = "arm64"
	_, otherKey, err := second.Normalize()
	require.NoError(t, err)
	require.NotEqual(t, firstKey, otherKey)
	_, _, err = (Target{Platform: "other"}).Normalize()
	require.Error(t, err)
}
