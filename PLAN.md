# Plan

Afterspark tests the real running app, not a model of it.

## v0.1: one command, one honest answer (built)

- [x] Steady (open-loop) traffic: requests are sent on schedule, whether or not earlier ones have finished
- [x] A proxy that sits in front of a dependency, slows it down for a set time, then stops
- [x] A verdict: recovered or stuck, with stuck confirmed by cutting the traffic
- [x] Two practice apps with known answers: one built to get stuck, one fixed

Done when both practice apps get the right verdict 10 times out of 10. They did, through the real command.

## v0.2: find the tipping point (built)

- [x] `afterspark find`: the load at which a short shock becomes a lasting outage
- [x] Checked on the practice apps, where the answer can be calculated
- [x] Checked on an app that was not written for this project: [Caddy](examples/caddy)
- [x] Checked with a real database behind the app: [MySQL](examples/mysql)

Only the load is searched. How long the shock lasts is set by hand.

## v0.3: run it where apps run (built)

- [x] Exit codes, JSON and Prometheus metrics
- [x] A report page to open in a browser
- [x] A second kind of shock: the dependency is gone, not slow
- [x] A GitHub Action that can block a release
- [x] A Docker image
- [x] [Kubernetes](examples/kubernetes): shock an app in a test cluster
- [x] `afterspark demo`, and downloads for Linux, macOS and Windows

CI runs the Action, the image and the Kubernetes example on every change.

## v0.4: real traffic (built)

- [x] `--requests`: a mix of pages, POSTs, headers and bodies, with secrets read from the environment
- [x] Each kind of request judged by itself, so a rare page that stays down is not missed
- [x] When requests fail before any shock, say why
- [x] Checked on the practice app: when half the requests need no query, the tipping point doubles

## Results on real apps (done)

Published results for popular open source apps, with the steps to repeat them.

- [x] [Gogs](examples/gogs), with the cause confirmed by a small patch
- [x] A tested fix for the current Gogs release, 0.14.4 ([sent to Gogs](https://github.com/gogs/gogs/pull/8749))
- [x] [Gitea](examples/gitea), compared with Gogs
- [x] Both again with the database gone

## Ideas for later

- More apps, with more trials each
- Requests that use an earlier reply, such as a login that hands out a new token
- More kinds of shock

## Background

- Bronson et al., "Metastable Failures in Distributed Systems", HotOS 2021
- Huang et al., "Metastable Failures in the Wild", OSDI 2022
