# github-utils

A terminal UI for managing GitHub repositories in bulk, powered by the `gh` CLI.

## Requirements

- [Go](https://golang.org) 1.24+
- [gh CLI](https://cli.github.com) — authenticated with the `delete_repo` scope

```sh
gh auth login
gh auth refresh -s delete_repo
```

## Install

```sh
go build -o github-utils .
./github-utils
```

## Capabilities

| Action | Key |
|---|---|
| Select / deselect repo | `Space` or `Enter` |
| Select / deselect all | `Ctrl+A` |
| Open repo in browser | `O` |
| Archive selected | `A` |
| Change visibility (public/private) | `V` |
| Delete selected | `D` |
| Toggle sort by date | `S` |
| Search by name | `/` |
| Quit | `Q` |

Each bulk action (archive, visibility, delete) shows a confirmation modal followed by a live progress log streaming `gh` output per repository.

On startup the app runs preflight checks for `gh` installation, authentication, and required token scopes before loading repositories.

## Dependencies

| Package | Purpose |
|---|---|
| [`github.com/rivo/tview`](https://github.com/rivo/tview) | Terminal UI framework |
| [`github.com/gdamore/tcell/v2`](https://github.com/gdamore/tcell) | Terminal cell rendering and input |
