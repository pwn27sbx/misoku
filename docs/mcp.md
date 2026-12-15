# Misoku MCP Server

`misoku mcp` runs a local [Model Context Protocol](https://modelcontextprotocol.io/) server over stdio so AI agents (Claude Code, OpenCode, Antigravity) can read and write a Misoku vault using Misoku's own rules: `[[wiki link]]` resolution, backlinks, link graph, tags, atomic saves, automatic relinking on rename/move, OS Trash instead of permanent delete, and rendered pages as PNG images.

## Command

```sh
misoku mcp [--dir <folder>] [--read-only] [--no-activity]
```

- **Vault resolution** matches `misoku`: `--dir <folder>`, then `$MISOKU_WORKSPACE`, then `notes_dir` in `config.json`, then the current working directory. If the folder does not exist, `misoku mcp` exits with an error — it never creates a vault.
- **`--read-only`** registers only the 9 read tools and the read-only resources (no write tools).
- **`--no-activity`** disables writing the per-process agent activity heartbeat file (also controlled by `"agent_activity": false` in `config.json`).
- **Agent activity file:** when enabled, each running MCP process writes a small JSON heartbeat (`{client, heartbeat, actions}`) atomically to `os.UserCacheDir()/misoku/agents/<sha256(vault)[:16]>-<pid>.json` (never inside the vault) every 10 s and removes it on clean exit.
- **`stdout`** carries only MCP JSON-RPC frames; diagnostics and errors go to **`stderr`**.

## Setup

### Claude Code

```sh
claude mcp add misoku -- misoku mcp
```

For a specific vault or read-only access:

```sh
claude mcp add misoku -- misoku mcp --dir ~/Notes --read-only
```

### OpenCode

Add a local MCP entry in `opencode.json`:

```json
{
  "mcp": {
    "misoku": {
      "type": "local",
      "command": ["misoku", "mcp"],
      "enabled": true
    }
  }
}
```

### Antigravity

Add a stdio MCP server entry in the Antigravity CLI MCP configuration (`~/.gemini/config/mcp_config.json`; the `agy` CLI reads this file):

```json
{
  "mcpServers": {
    "misoku": {
      "command": "misoku",
      "args": ["mcp"]
    }
  }
}
```

## Safety Rules

- **Optimistic concurrency (`expected_hash`):** Every tool that modifies an existing note requires the `expected_hash` (lowercase hex SHA-256 of the raw file bytes on disk) returned by `misoku_read_note`. If the file changed since it was read, the tool refuses with a `conflict` error and returns the current hash.
  - Note: two MCP server processes pointed at the same vault share no OS file lock; the `expected_hash` check immediately before each write is the protection between processes.
- **Vault confinement:** Every read and write validates its path through `core.ConfinedPath`: absolute paths, `..` traversal, `.git` paths, dangling symlinks, and symlinks resolving outside the vault are refused. Symlinked notes pointing outside the vault are never listed, read, or written.
- **Atomic writes & line endings:** Writes go through `core.WriteFileAtomic`. `misoku_read_note` returns LF-normalised text, `misoku_edit_note` matches against LF-normalised text, and existing CRLF files keep CRLF on disk.
- **Trash-only deletes:** `misoku_delete_note` checks `core.HasTrash()` first and refuses on systems without Trash support (such as Windows). It never performs a permanent delete.
- **No arbitrary local file reads on attach:** `misoku_attach_file` accepts base64 content (up to 20 MB), never a local filesystem path, and rejects filenames containing path separators or a leading dot.
- **Coexistence with the running Misoku app:** When Misoku is open on the same vault, a clean open buffer reloads in place on external MCP edits. A dirty open buffer keeps the user's unsaved edits and, when saved, preserves the MCP edit as a conflict copy. Conflict copies appear as normal notes in `misoku_list_notes`.

## Resources

| URI | MIME Type | Description |
| --- | --- | --- |
| `misoku://notes` | `application/json` | Sorted vault note index (`id`, `title`, `updated_at`), capped at 5000 entries with a `truncated` flag. |
| `misoku://note/{+id}` | `text/markdown` | LF-normalised Markdown content of a single note by vault-relative ID. |

## Read Tools

Every tool accepting `note` accepts a vault-relative ID (`Ideas/Plan.md`), a title (`Plan`), or a wiki target (`[[Plan]]`). Ambiguous or missing targets return an error listing up to 10 candidate IDs.

| Tool | Inputs | Example |
| --- | --- | --- |
| `misoku_list_notes` | `folder?`, `tag?`, `limit?` (default 200, max 5000), `include_folders?` (entries include additive `status` and `progress {done, total}` when present) | `{"folder": "Projects", "tag": "go"}` |
| `misoku_search` | `query`, `limit?` (default 50, max 500), `case_sensitive?` | `{"query": "roadmap", "limit": 20}` |
| `misoku_read_note` | `note` (returns additive `status` and `progress {done, total}` when present) | `{"note": "[[Architecture]]"}` |
| `misoku_backlinks` | `note` | `{"note": "Architecture.md"}` |
| `misoku_graph_neighbors` | `note`, `depth?` (1–3, default 1) | `{"note": "Architecture", "depth": 2}` |
| `misoku_tags` | `tag?` | `{}` or `{"tag": "project/core"}` |
| `misoku_unlinked_mentions` | `note` | `{"note": "Architecture"}` |
| `misoku_resolve_link` | `target`, `from_id?` | `{"target": "Plan", "from_id": "Ideas/Index.md"}` |
| `misoku_render_note` | `note`, `cols?` (40–200, default 100), `max_tiles?` (1–12, default 4) | `{"note": "Architecture", "cols": 100, "max_tiles": 4}` |

## Write Tools (disabled with `--read-only`)

| Tool | Inputs | Example |
| --- | --- | --- |
| `misoku_create_note` | `path`, `content?`, `frontmatter?` | `{"path": "Ideas/MCP", "frontmatter": {"tags": ["mcp", "go"]}, "content": "# MCP\n"}` |
| `misoku_create_folder` | `path` | `{"path": "Projects/2026"}` |
| `misoku_write_note` | `note`, `content`, `expected_hash` | `{"note": "Ideas/MCP.md", "content": "# Updated\n", "expected_hash": "<sha256>"}` |
| `misoku_edit_note` | `note`, `old_text`, `new_text`, `expected_hash`, `replace_all?` | `{"note": "Ideas/MCP.md", "old_text": "draft", "new_text": "active", "expected_hash": "<sha256>"}` |
| `misoku_append_note` | `note`, `text`, `expected_hash`, `under_heading?` | `{"note": "Ideas/MCP.md", "text": "- Ship v1", "under_heading": "Tasks", "expected_hash": "<sha256>"}` |
| `misoku_set_frontmatter` | `note`, `fields` (string, `[string]`, or `null`), `expected_hash` | `{"note": "Ideas/MCP.md", "fields": {"status": "done", "draft": null}, "expected_hash": "<sha256>"}` |
| `misoku_rename_note` | `note`, `new_title`, `expected_hash`, `update_links?` (default `true`) | `{"note": "Ideas/MCP.md", "new_title": "MCP Server", "expected_hash": "<sha256>"}` |
| `misoku_move_note` | `note`, `dest_folder`, `expected_hash`, `update_links?` (default `true`) | `{"note": "Ideas/MCP Server.md", "dest_folder": "Projects", "expected_hash": "<sha256>"}` |
| `misoku_delete_note` | `note`, `expected_hash` | `{"note": "Ideas/Old.md", "expected_hash": "<sha256>"}` |
| `misoku_attach_file` | `note`, `filename`, `content_base64` (max 20 MB) | `{"note": "Ideas/MCP.md", "filename": "diagram.png", "content_base64": "<base64>"}` |
| `misoku_link_mentions` | `note`, `in_notes`, `expected_hashes` | `{"note": "MCP Server", "in_notes": ["Index.md"], "expected_hashes": {"Index.md": "<sha256>"}}` |
