package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"strconv"
	"strings"

	"github.com/prometheus/common/model"
	"github.com/prometheus/prometheus/discovery/targetgroup"
	"tailscale.com/client/tailscale/v2"
)

const (
	tsLabel                                = model.MetaLabelPrefix + "tailscale_"
	deviceLabel                            = tsLabel + "device_"
	tsLabelDeviceAddresses                 = deviceLabel + "addresses"
	tsLabelDeviceID                        = deviceLabel + "id"
	tsLabelDeviceName                      = deviceLabel + "name"
	tsLabelDeviceHostname                  = deviceLabel + "hostname"
	tsLabelDeviceUser                      = deviceLabel + "user"
	tsLabelDeviceClientVersion             = deviceLabel + "client_version"
	tsLabelDeviceOS                        = deviceLabel + "os"
	tsLabelDeviceUpdateAvailable           = deviceLabel + "update_available"
	tsLabelDeviceAuthorized                = deviceLabel + "authorized"
	tsLabelDeviceIsExternal                = deviceLabel + "is_external"
	tsLabelDeviceKeyExpiryDisabled         = deviceLabel + "key_expiry_disabled"
	tsLabelDeviceBlocksIncomingConnections = deviceLabel + "blocks_incoming_connections"
	tsLabelDeviceEnabledRoutes             = deviceLabel + "enabled_routes"
	tsLabelDeviceAdvertisedRoutes          = deviceLabel + "advertised_routes"
	tsLabelDeviceTags                      = deviceLabel + "tags"
)

type Discovery struct {
	tagSeparator string
	url          string
	client       *tailscale.Client
	logger       *slog.Logger
}

func NewDiscovery(conf *SDConfig, logger *slog.Logger) (*Discovery, error) {
	if logger == nil {
		logger = slog.Default()
	}

	if conf.URL == "" {
		conf.URL = "https://api.tailscale.com"
	}

	baseURL, err := url.Parse(conf.URL)
	if err != nil {
		return nil, fmt.Errorf("invalid API URL %q: %w", conf.URL, err)
	}

	tsClient := &tailscale.Client{
		BaseURL: baseURL,
		APIKey:  conf.APIToken,
		Tailnet: conf.Tailnet,
	}

	d := &Discovery{
		client:       tsClient,
		url:          conf.URL,
		tagSeparator: conf.TagSeparator,
		logger:       logger,
	}
	return d, nil
}

func (d *Discovery) refresh(ctx context.Context) (list []*targetgroup.Group, err error) {
	tsDevices, err := d.client.Devices().List(ctx)
	if err != nil {
		failuresCount.Inc()
		return nil, err
	}

	for _, device := range tsDevices {
		// a device without addresses has no usable target address
		if len(device.Addresses) == 0 {
			d.logger.Warn("skipping device without addresses", "device_id", device.ID, "name", device.Name)
			continue
		}

		// Each device forms it's own group since each device has unique labels
		tg := &targetgroup.Group{
			// Use a pseudo-URL as source.
			Source: d.url,
		}

		// labelset to hold the actual metadata labels
		labels := model.LabelSet{
			tsLabelDeviceID:                        model.LabelValue(device.ID),
			tsLabelDeviceOS:                        model.LabelValue(device.OS),
			tsLabelDeviceClientVersion:             model.LabelValue(device.ClientVersion),
			tsLabelDeviceName:                      model.LabelValue(device.Name),
			tsLabelDeviceHostname:                  model.LabelValue(device.Hostname),
			tsLabelDeviceUser:                      model.LabelValue(device.User),
			tsLabelDeviceIsExternal:                model.LabelValue(strconv.FormatBool(device.IsExternal)),
			tsLabelDeviceAuthorized:                model.LabelValue(strconv.FormatBool(device.Authorized)),
			tsLabelDeviceUpdateAvailable:           model.LabelValue(strconv.FormatBool(device.UpdateAvailable)),
			tsLabelDeviceKeyExpiryDisabled:         model.LabelValue(strconv.FormatBool(device.KeyExpiryDisabled)),
			tsLabelDeviceBlocksIncomingConnections: model.LabelValue(strconv.FormatBool(device.BlocksIncomingConnections)),
		}

		// the address has a special label that can be used
		labels[model.AddressLabel] = model.LabelValue(device.Addresses[0])

		addresses := d.tagSeparator + strings.Join(device.Addresses, d.tagSeparator) + d.tagSeparator
		labels[tsLabelDeviceAddresses] = model.LabelValue(addresses)

		if len(device.Tags) > 0 {
			tags := d.tagSeparator + strings.Join(device.Tags, d.tagSeparator) + d.tagSeparator
			labels[tsLabelDeviceTags] = model.LabelValue(tags)
		}

		if len(device.EnabledRoutes) > 0 {
			tags := d.tagSeparator + strings.Join(device.EnabledRoutes, d.tagSeparator) + d.tagSeparator
			labels[tsLabelDeviceEnabledRoutes] = model.LabelValue(tags)
		}
		if len(device.AdvertisedRoutes) > 0 {
			tags := d.tagSeparator + strings.Join(device.AdvertisedRoutes, d.tagSeparator) + d.tagSeparator
			labels[tsLabelDeviceAdvertisedRoutes] = model.LabelValue(tags)
		}

		tg.Targets = append(tg.Targets, labels)
		tg.Labels = labels

		// we add each device their targetgroup to the list to return
		list = append(list, tg)
	}

	return list, nil
}
