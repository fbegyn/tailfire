package main

import "github.com/prometheus/client_golang/prometheus"

var failuresCount = prometheus.NewCounter(
	prometheus.CounterOpts{
		Name: "tailfire_sd_failures_total",
		Help: "Number of tailscale service discovery refresh failures.",
	})
