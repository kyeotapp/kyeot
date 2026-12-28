# Answers the app and the server share

The app cannot call the server's Go functions, so both sides solve the same files. Each file is a list of cases, and the tests of both sides read every case.

| File | Server | App |
|---|---|---|
| `row_keys.json` | `store.RowKey` | `rowKey` in `ui/listMarks.ts` |
| `data_paths.json` | `resolve` in `data.go` | `resolve` in `ui/data.ts` |
| `costs_blocks.json` | `ExpandCosts`, `FoldCosts`, `AgentBlock` in `parts.go` | `expandCosts`, `foldCosts`, `storedAt` in `ui/costsExpand.ts` |

This folder is the source. The app keeps a copy, made by its `scripts/sync-contract.sh`, and its contract check fails when the copy differs.

A case where the two sides answer differently today keeps both answers, so that nobody changes one by accident: `app` in `data_paths.json` is the app's answer.

`picks` in `costs_blocks.json` number a block a person picks. `drawn` is its place as the app draws it. For a server without `costs.blocks` the app sends `stored` and `label` instead. `agent` is the place in the blocks the agent reads. `agentFromLabel` is there when `stored` and `label` lead to another block: two blocks had the same old name.
