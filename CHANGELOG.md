# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.0.1] - 2026-06-10
### Added
- Initial scaffolding for `defra-control`, an embedded-node TUI for DefraDB.
- Bubble Tea UI with Overview, Peers, Replicators, Topology, Events tabs.
- In-process subscription to the DefraDB event bus for real-time updates.
- Periodic snapshot collector as a self-healing fallback for missed events.
- ASCII star topology renderer for the local node and its connected peers.
- `deploy/docker-compose.yml` scale rig (seed + N worker nodes) for dev testing.
