# items-merger

Merges patches into a [Nadybot](https://github.com/Nadybot/Nadybot) item data
export: it adds templates and families that are missing from the export of a
client extraction, raises the version and writes everything a bot needs to
download it.

## Build

```sh
go build
```

Prebuilt static binaries for Linux (amd64, arm64) are attached to every
[release](https://github.com/Nadybot/items-merger/releases). Pushing a tag
`v*` or publishing a release builds them.

## Usage

```sh
items-merger --base base/rk5-items.json \
             --patch 'patches/rk5/*.json' \
             --out public/rk5-items.json \
             --gzip
```

| Option    | Meaning |
|-----------|---------|
| `--base`  | The export to patch. Required. |
| `--patch` | A patch file or glob (quote it); may be repeated. Optional. |
| `--out`   | The export to write. Required. |
| `--gzip`  | Also write `<out>.gz`. |

It writes `<out>`, optionally `<out>.gz`, the entries for `<out>` and
`<out>.version` in `SHA256SUMS` in the same directory (other entries are
kept), and `<out>.version` last. Do not run it for several dimensions into the
same directory at the same time.

### Version

The base's version must end in a two-digit counter, e.g. `18.08.58.03`. Each
patch file raises it by one: with 4 patch files, the output has `18.08.58.07`.
Without patches, the output is identical to the base.

## Patches

A patch has the format of the export, but only `templates` and/or `families`:

```json
{
	"templates": {
		"162222": {
			"name": "Programmed Photon Particle Emitter (Shape Soft Armor)",
			"ql": 60,
			"stats": {"0": 1, "30": 1, "79": 144476},
			"froob_friendly": true
		}
	},
	"families": [
		{"name": "Unfinished Summer SMP", "items": [[[157451, 1], [157452, 200]]]}
	]
}
```

Patches only add. The run aborts and writes nothing if a patch would replace
a template, put a template into a second family, reference a missing
template, use a QL outside 1..500, or contains unknown keys. See
[AGENTS.md](AGENTS.md) for the full list.

## License

[AGPL-3.0](LICENSE)
