# Painless Documentation

Documentation index for **Painless** (`painless-new`) — a clean, upgraded native Go desktop media organizer for external drives, built on [MyGo](https://github.com/egoist/mygo) and [Onevra](https://github.com/oneo-me/onevra).

- **Last updated:** 2026-12-26
- **Status tracker:** [Implementation Status](implementation/status.md)

## Core Guides

- [Getting Started](getting-started.md) — prerequisites, MyGo tooling (`doctor`, `dev`, `vet`, `build`), live-preview workflow, and tests.
- [Architecture](architecture.md) — modular package layout, vertical-slice development, Onevra UI foundation, dependency rules, and upgrades over original Painless.
- [Configuration](configuration.md) — `mygo.json`, portable drive files (`.media_library.db`, `.media_thumbnails/`, `.painless/settings.json`), and runtime defaults.

## Living Trackers & Indexes

| Section | Purpose | Link |
| :--- | :--- | :--- |
| **Implementation Status** | Single source of truth for features, active bugs, and app flows | [implementation/status.md](implementation/status.md) |
| **Workflow & Status Definitions** | Rules for vertical slices, docs updates, and Conventional Commits | [implementation/README.md](implementation/README.md) |
| **Features** | Per-feature specifications and completed feature docs | [features/README.md](features/README.md) |
| **App Flows** | End-to-end user & system journeys (onboarding → final state) | [flows/README.md](flows/README.md) |
| **Custom UI Components** | Reusable custom UI widget catalog and Onevra reuse-first guide | [components/README.md](components/README.md) |
| **Bug Reports** | Tracked bugs (`BUG-NNN`) with reproduction, root cause, and fix status | [bugs/README.md](bugs/README.md) |
