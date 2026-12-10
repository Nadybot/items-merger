# AGENTS.md

Notes for coding agents working on this repository. Read this first.

## Purpose

`items-merger` adds our own items to the item data export that Nadybot imports
(one export per dimension, served at `https://items.aobots.org/rk{dimension}-items.json`
for RK4, RK5 and RK19; Lost Eden has its own export and is out of scope). It
runs only on the server that publishes the exports.

The published export is always regenerated from the base (the export of a
client extraction) plus the patches, never edited in place, so a new extraction
does not lose our additions.

The export format is specified in Nadybot's
`src/Modules/ITEMS_MODULE/FORMAT.md` (importer:
`src/Modules/ITEMS_MODULE/Import/ItemImporter.php`, `ItemDataController.php`).

## Decisions (by the maintainer; do not change without asking)

- **Language:** Go, standard library only, one binary.
- **CLI:** `items-merger --base <export> --patch <file|glob>... --out <export> [--gzip]`.
  `--patch` may be repeated; each glob is expanded and sorted by name. A file
  given twice is an error.
- **Version:** the base's version ends in a two-digit counter as its fourth or
  later part (`18.08.58.03`: game version `18.08.58`, counter `03`). Every
  patch file raises the counter by one: base `18.08.58.03` plus 4 patch files
  gives `18.08.58.07`. Always two digits; a version without a counter or a
  counter above 99 is an error.
- **Patches never replace anything.** A patch only adds templates and/or
  families. The run aborts, without writing anything, if:
  - a patch template's AOID already exists in the base or in another patch,
    or twice in the same patch;
  - a family AOID has no template (in the base or any patch);
  - a family AOID is already in a base family or another patch family;
  - a QL is outside 1..500, low QL is above high QL, or an item has not 1 or 2
    steps;
  - a patch template has no `ql` and is in no family (it would never become
    an item);
  - a patch has a top-level key other than `templates`/`families`, a template
    or family has an unknown field (matched exactly, case-sensitive), a name is
    missing or empty, a buff is not an integer or non-empty integer list, or
    the patch adds nothing.
- **Patch format:** the export format, only `templates` and `families` (no
  `version`). Any JSON layout (pretty-printed is fine).
- **Not in git:** base exports, patches and output are not committed (see
  `.gitignore`). Maybe later.
- **Not-in-game list:** not touched; patches only add items that are in the
  game.
- **License:** AGPL-3.0.
- **Releases:** `.github/workflows/release.yml` runs only for tags `v*` and
  published releases: vet, test, build static `linux/amd64` and `linux/arm64`
  binaries (`items-merger-linux-<arch>`) plus their `SHA256SUMS`, and attach
  them to the tag's release (created with generated notes if missing). No CI
  on ordinary pushes.

## Output

Written next to each other, each atomically (temp file + rename), in this
order so bots never see a new `.version` before the export:

1. `<out>`: the export in the published layout (below).
2. `<out>.gz` with `--gzip`.
3. `SHA256SUMS` in the directory of `<out>`, `sha256sum(1)` format: the
   entries for `<out>` (hash of the uncompressed file) and `<out>.version` are
   replaced in place (appended if missing), all other lines are kept. Nadybot
   verifies both files; a stale `.version` hash would abort every bot's
   update. The `.gz` gets no entry (bots hash the uncompressed data). The live
   file is `https://items.aobots.org/SHA256SUMS`: one file for all
   dimensions (`rk4`, `rk5`, `rk6` exports and `.version` files, the
   not-in-game lists).
4. `<out>.version`: the version plus a newline.

Runs for several dimensions into the same directory must not run in
parallel: `SHA256SUMS` is read, changed and rewritten without a lock.

### Published layout

Must stay byte-identical to the existing exports, so that a run without
patches reproduces the base exactly (`TestRoundTrip`, and checked against the
real RK5 export):

```
{"version":"18.08.58.03",
"families":[
{"items":[[[85738,1],[21793,199]],[[21793,200]]]},
{"name":"Clan Application Form","items":[[[81757,1]],[[81756,40]],[[81755,201]]]},
...
{"items":[[[306162,1],[306163,1]]]}
],
"templates":{
"21601":{"ql":1,"name":"Ammo: Flamethrower Ammunition","stats":{"0":-2143288317,"30":517,"76":0,"79":32168,"298":0}},
...
"306201":{"ql":250,"name":"Mausser Particle Railgun","types":["Weapon"],"buffs":{"168":50,"276":25,"277":25},"stats":{...},"froob_friendly":false}
}}
```

- One family or template per line; file ends with `}}\n`.
- Families: base order, then patch families in patch file order. Keys `name`
  (if any), `items`.
- Templates: sorted by AOID numerically. Template keys in the order `ql`,
  `name`, `types`, `buffs`, `stats`, `froob_friendly`; stat and buff IDs in
  numeric order. Base templates/families are copied as raw compact JSON and
  never re-encoded. No HTML escaping, UTF-8 as-is.

## Code

- `export.go`: loading the base and patches, per-file checks, compact output.
- `merge.go`: version bump and the cross-file checks.
- `main.go`: CLI, writing files, `SHA256SUMS`.
- `merge_test.go`: round trip, merge output, every error case.

`go vet ./... && go test ./...` must pass; keep `gofmt`.

## Patch data

- `patches/rk5/recipe-missing-items.json`: items the Nadybot recipes need that
  are missing from the RK5 export 18.08.58.03 (tradeskill intermediates,
  QL1/QL200 templates of 8 "Unfinished" weapons as families, Bracelet of Arul
  Saba, the 'Screech' pocket boss patterns). Taken from `aoitems.db` (another
  program's DB export, tblAOItems); all `froob_friendly: true` as decided by
  the maintainer. Buffs: none of these items has wear effects in that DB.
  Types: only the bracelet is equipment (`Wrists`).
- `aoitems.db` has ~17,700 items the export does not contain. That is
  intentional (implants by the thousand, search noise). Do not add them
  wholesale.

## Working rules

- The maintainer writes German; reply in German. Code, comments, docs and
  commit messages in English.
- Never commit (commits are GPG-signed and need a TTY): stage with `git add`
  and hand over the commit message. No `Co-Authored-By` trailer. Never push,
  tag or publish.
- Formats, names, CLI and public interfaces are the maintainer's decisions:
  propose with a recommendation and an example, then wait.
