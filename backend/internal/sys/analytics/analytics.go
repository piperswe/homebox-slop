// Package analytics provides analytics function that sends data to a remote server.
package analytics

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/shirou/gopsutil/v4/host"

	"github.com/rs/zerolog/log"
)

var startTime = time.Now()

type Data struct {
	Domain string                 `json:"domain"`
	Name   string                 `json:"name"`
	URL    string                 `json:"url"`
	Props  map[string]interface{} `json:"props"`
}

// payload builds the optional telemetry report even when platform metadata
// cannot be collected (e.g. a restricted container).
func payload(version, buildInfo string, hostData *host.InfoStat) Data {
	props := map[string]interface{}{
		"version":    version + "/" + buildInfo,
		"uptime_min": time.Since(startTime).Minutes(),
	}
	if hostData != nil {
		props["os"] = hostData.OS
		props["platform"] = hostData.Platform
		props["platform_family"] = hostData.PlatformFamily
		props["platform_version"] = hostData.PlatformVersion
		props["kernel_arch"] = hostData.KernelArch
		props["virt_type"] = hostData.VirtualizationSystem
	}
	return Data{
		Domain: "homebox.software",
		URL:    "https://homebox.software/stats",
		Name:   "stats",
		Props:  props,
	}
}

func Send(version, buildInfo string) error {
	hostData, err := host.Info()
	if err != nil {
		log.Debug().Err(err).Msg("optional analytics host metadata unavailable")
	}
	analytics := payload(version, buildInfo, hostData)
	jsonBody, err := json.Marshal(analytics)
	if err != nil {
		log.Error().Err(err).Msg("failed to marshal analytics data")
		return err
	}
	bodyReader := bytes.NewReader(jsonBody)
	req, err := http.NewRequest("POST", "https://a.sysadmins.zone/api/event", bodyReader)
	if err != nil {
		log.Error().Err(err).Msg("failed to create analytics request")
		return err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Homebox/"+version+"/(https://homebox.software)")

	client := &http.Client{
		Timeout: 10 * time.Second,
	}

	res, err := client.Do(req)
	if err != nil {
		log.Error().Err(err).Msg("failed to send analytics request")
		return err
	}

	defer func() {
		err := res.Body.Close()
		if err != nil {
			log.Error().Err(err).Msg("failed to close response body")
		}
	}()
	if res.StatusCode < http.StatusOK || res.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("analytics endpoint returned HTTP %d", res.StatusCode)
	}
	return nil
}
