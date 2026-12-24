# Plan

Afterspark tests the real running app, not a model of it.

## v0.1: one command, one honest answer

- [ ] Steady (open-loop) traffic: requests are sent on schedule, whether or not earlier ones have finished
- [x] A proxy that sits in front of a dependency, slows it down for a set time, then stops
- [ ] A verdict: recovered or stuck, with stuck confirmed by cutting the traffic
- [x] Two practice apps with known answers: one built to get stuck, one fixed

Written in Go, with no Docker needed.

Done when: both practice apps get the right verdict 10 times out of 10.

## v0.2: find the tipping point

Find the load at which a short shock becomes a permanent outage, on an app that was not written for this project. Only two things vary: how busy the app is, and how long the shock lasts.

This is the real test of the idea. If it is not reliable here, the approach gets rethought before anything else is built.

## v0.3: run it where apps run

Docker, Kubernetes, Prometheus metrics, and a GitHub check that can block a release.

## v0.4: benchmark

Published results for popular open source apps, with the steps to repeat them.

## Background

- Bronson et al., "Metastable Failures in Distributed Systems", HotOS 2021
- Huang et al., "Metastable Failures in the Wild", OSDI 2022
