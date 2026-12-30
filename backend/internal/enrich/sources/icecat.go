package sources

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/sysadminsmedia/homebox/backend/pkgs/gtin"
)

// IcecatProduct is the public product sheet, including unused document hints.
type IcecatProduct struct {
	Brand, Name, ProductCode, Category, Title string
	GTINs                                     []string
	Specs                                     map[string]string
	ManualURLs                                []string
}

type icecatLabel struct{ Name struct{ Value string } }
type icecatResponse struct {
	StatusCode int
	Data       struct {
		GeneralInfo struct {
			Brand, ProductName, BrandPartCode, Title string
			GTIN                                     []string
			Category                                 icecatLabel
			Description                              struct{ ManualPDFURL string }
		}
		FeaturesGroups []struct {
			Features []struct {
				Feature           icecatLabel
				PresentationValue string
			}
		}
		Multimedia []struct{ Type, URL string }
	}
}

// LookupIcecat requests one Open Icecat sheet by barcode. A restricted
// product, like an unknown barcode, supplies no evidence.
func LookupIcecat(ctx context.Context, r Requester, user, code string) (IcecatProduct, bool, error) {
	barcode, valid := gtin.Parse(code)
	if !valid || strings.TrimSpace(user) == "" {
		return IcecatProduct{}, false, nil
	}
	params := url.Values{"UserName": {user}, "GTIN": {barcode}, "lang": {"en"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://live.icecat.biz/api?"+params.Encode(), nil)
	if err != nil {
		return IcecatProduct{}, false, err
	}
	resp, err := r.Do("icecat", req)
	if err != nil {
		return IcecatProduct{}, false, err
	}
	defer func() { _ = resp.Body.Close() }()
	var result icecatResponse
	err = json.NewDecoder(resp.Body).Decode(&result)
	switch result.StatusCode {
	case 8, 9, 12, 14, 15, 16, 17:
		return IcecatProduct{}, false, nil
	}
	if result.StatusCode == 0 && resp.StatusCode == http.StatusNotFound {
		return IcecatProduct{}, false, nil
	}
	if err != nil || resp.StatusCode != http.StatusOK || result.StatusCode != 0 && result.StatusCode != 200 {
		return IcecatProduct{}, false, errors.New("icecat lookup failed")
	}
	info := result.Data.GeneralInfo
	p := IcecatProduct{Brand: info.Brand, Name: info.ProductName, Title: info.Title, ProductCode: info.BrandPartCode, GTINs: info.GTIN, Category: info.Category.Name.Value, Specs: map[string]string{}}
	if p.Name == "" && p.ProductCode == "" && p.Title == "" {
		return IcecatProduct{}, false, nil
	}
	for _, group := range result.Data.FeaturesGroups {
		for _, f := range group.Features {
			if f.Feature.Name.Value != "" {
				p.Specs[f.Feature.Name.Value] = f.PresentationValue
			}
		}
	}
	if manual := info.Description.ManualPDFURL; manual != "" {
		p.ManualURLs = append(p.ManualURLs, manual)
	}
	for _, media := range result.Data.Multimedia {
		if (strings.EqualFold(media.Type, "manual pdf") || strings.EqualFold(media.Type, "manual")) && media.URL != "" && !slices.Contains(p.ManualURLs, media.URL) {
			p.ManualURLs = append(p.ManualURLs, media.URL)
		}
	}
	return p, true, nil
}
