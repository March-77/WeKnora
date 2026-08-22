---
name: presentation-generator
description: Generate a downloadable PowerPoint deck from a structured JSON outline containing bullet and table slides. Use when a user asks to create a PPTX presentation from supplied titles, talking points, or tabular data.
---

# Presentation Generator

Use `scripts/generate_presentation.py` to turn a validated JSON outline into a
PowerPoint file. The standard sandbox template already includes
`python-pptx`; do not install packages during a skill run.

Pass a staged JSON file as the first argument:

```json
{
  "skill_name": "presentation-generator",
  "script_path": "scripts/generate_presentation.py",
  "args": ["/workspace/input/outline.json"]
}
```

The script also accepts JSON on stdin and an optional `--output deck.pptx`
override. It writes only beneath `$WEKNORA_SKILL_OUTPUT_DIR` and emits:

- `<name>.pptx`, generated atomically;
- `<name>.thumbnail.png`, a passive read-only fallback when the browser PPTX renderer fails;
- `<name>.manifest.json`, containing kind, MIME, title, entrypoint, byte size,
  SHA-256, and preview status.

## Input schema

The root object requires `title` and one or more `slides`. It may also contain
`subtitle`, `author`, and `output_file`.

Each slide requires `title` and may be one of:

- a bullet slide with `bullets`, whose items are strings or
  `{"text": "...", "level": 0}` objects;
- a table slide with `table.headers` and rectangular `table.rows`;
- a section slide with neither content field.

Do not put `bullets` and `table` on the same slide. Keep the provided order and
wording unless the user asks for editorial changes. See
`fixtures/sample.json` for a complete example.

On success, treat the emitted PPTX as the user-facing artifact. On validation
failure, fix the JSON described by the deterministic `presentation:error`
message and rerun; never bypass filename, size, or layout limits.
