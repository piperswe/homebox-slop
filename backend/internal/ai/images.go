package ai

import (
	"bytes"
	"context"
	"io"
	"net/http"

	"github.com/sysadminsmedia/homebox/backend/internal/data/search/embed"
)

type nativeTransport struct{ binding Binding }

func (t nativeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer func() { _ = req.Body.Close() }()
	endpoint, err := t.binding.endpoint()
	if err != nil || req.URL.String() != endpoint || req.Method != http.MethodPost {
		return nil, ErrPolicy
	}
	raw, err := io.ReadAll(io.LimitReader(req.Body, (32<<20)+1))
	if err != nil || len(raw) > 32<<20 {
		return nil, ErrInvalid
	}
	reply, err := t.binding.invoke(req.Context(), raw, 1<<20, nil)
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(reply)), Header: http.Header{}, Request: req}, nil
}

type imageEncoder struct {
	b      Binding
	native embed.JointImageProvider
}

// Images creates a guarded native image adapter.
func (b Binding) Images() embed.JointImageProvider {
	endpoint, _ := b.endpoint()
	return imageEncoder{b, embed.ManagedImage(b.contract().dialects[opImage], endpoint, b.profile.Model, b.profile.Dimensions, &http.Client{Transport: nativeTransport{b}})}
}
func (e imageEncoder) EmbedImage(ctx context.Context, data []byte) ([]float32, error) {
	if !e.b.Allows(FeaturePhotos) {
		return nil, ErrPolicy
	}
	return e.native.EmbedImage(embed.ManagedContext(ctx), data)
}
func (e imageEncoder) EmbedText(ctx context.Context, text string) ([]float32, error) {
	if !e.b.profile.CrossModal || !e.b.Allows("query") {
		return nil, ErrPolicy
	}
	return e.native.EmbedText(embed.ManagedContext(ctx), text)
}
func (e imageEncoder) EmbedJoint(ctx context.Context, text string, data []byte) ([]float32, error) {
	if !e.b.profile.Joint || !e.b.Allows(FeaturePhotos) {
		return nil, ErrPolicy
	}
	return e.native.EmbedJoint(embed.ManagedContext(ctx), text, data)
}

type detector struct {
	b      Binding
	native embed.RegionProvider
}

// Detector limits the number of approved regions retained per photo.
func (b Binding) Detector() embed.RegionProvider {
	endpoint, _ := b.endpoint()
	return detector{b, embed.ManagedRegions(b.contract().dialects[opRegions], endpoint, b.profile.Model, &http.Client{Transport: nativeTransport{b}})}
}
func (d detector) Regions(ctx context.Context, data []byte) ([]embed.Region, error) {
	return d.RegionsForIdentity(ctx, data, "")
}
func (d detector) RegionsForIdentity(ctx context.Context, data []byte, identity string) ([]embed.Region, error) {
	if !d.b.Allows(FeaturePhotos) {
		return nil, ErrPolicy
	}
	if !d.b.Allows("name") {
		identity = ""
	}
	boxes, err := embed.WithIdentityRegions(d.native, identity).Regions(embed.ManagedContext(ctx), data)
	if err != nil {
		return nil, err
	}
	for _, box := range boxes {
		if !box.Valid() {
			return nil, errProtocol
		}
	}
	return boxes[:min(len(boxes), d.b.profile.Regions)], nil
}
