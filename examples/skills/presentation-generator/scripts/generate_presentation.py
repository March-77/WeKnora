#!/usr/bin/env python3
"""Generate a PPTX and sidecar manifest from a bounded JSON outline."""

from __future__ import annotations

import argparse
import hashlib
import json
import os
from pathlib import Path
import sys
import tempfile
from typing import Any, NoReturn

from pptx import Presentation
from pptx.enum.text import PP_ALIGN
from pptx.util import Inches, Pt
from PIL import Image, ImageDraw


MAX_INPUT_BYTES = 2 * 1024 * 1024
MAX_SLIDES = 50
MAX_BULLETS = 12
MAX_BULLET_CHARS = 1_200
MAX_TABLE_COLUMNS = 8
MAX_TABLE_ROWS = 12
MAX_CELL_CHARS = 200
MAX_OUTPUT_NAME_CHARS = 128

PPTX_MIME = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
ROOT_KEYS = {"title", "subtitle", "author", "output_file", "slides"}
SLIDE_KEYS = {"title", "bullets", "table"}
TABLE_KEYS = {"headers", "rows"}
BULLET_KEYS = {"text", "level"}


class InputError(ValueError):
    """A stable, user-correctable input validation error."""


class OutputError(RuntimeError):
    """An output environment or persistence failure."""


def fail(code: str, message: str, exit_code: int = 2) -> NoReturn:
    print(f"presentation:error code={code} message={message}", file=sys.stderr)
    raise SystemExit(exit_code)


def parse_args(argv: list[str] | None = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="Generate a PPTX from a structured JSON outline."
    )
    parser.add_argument(
        "input",
        nargs="?",
        help="JSON input file; omit to read UTF-8 JSON from stdin",
    )
    parser.add_argument(
        "--output",
        help="safe .pptx filename overriding input.output_file",
    )
    return parser.parse_args(argv)


def _reject_duplicate_keys(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    result: dict[str, Any] = {}
    for key, value in pairs:
        if key in result:
            raise InputError(f"duplicate JSON key: {key}")
        result[key] = value
    return result


def read_json(input_path: str | None) -> Any:
    if input_path:
        path = Path(input_path)
        try:
            if path.stat().st_size > MAX_INPUT_BYTES:
                raise InputError(f"input exceeds {MAX_INPUT_BYTES} bytes")
            raw = path.read_bytes()
        except InputError:
            raise
        except OSError as exc:
            raise InputError(f"cannot read input file: {exc.strerror or exc}") from exc
    else:
        raw = sys.stdin.buffer.read(MAX_INPUT_BYTES + 1)
        if len(raw) > MAX_INPUT_BYTES:
            raise InputError(f"input exceeds {MAX_INPUT_BYTES} bytes")

    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError as exc:
        raise InputError("input must be UTF-8 JSON") from exc
    try:
        return json.loads(text, object_pairs_hook=_reject_duplicate_keys)
    except InputError:
        raise
    except json.JSONDecodeError as exc:
        raise InputError(f"invalid JSON at line {exc.lineno} column {exc.colno}") from exc


def _object(value: Any, location: str) -> dict[str, Any]:
    if not isinstance(value, dict):
        raise InputError(f"{location} must be an object")
    return value


def _strict_keys(value: dict[str, Any], allowed: set[str], location: str) -> None:
    unknown = sorted(set(value) - allowed)
    if unknown:
        raise InputError(f"{location} contains unknown field: {unknown[0]}")


def _text(
    value: Any,
    location: str,
    *,
    required: bool = True,
    max_chars: int = 200,
) -> str:
    if value is None and not required:
        return ""
    if not isinstance(value, str):
        raise InputError(f"{location} must be a string")
    normalized = value.strip()
    if required and not normalized:
        raise InputError(f"{location} must not be empty")
    if len(normalized) > max_chars:
        raise InputError(f"{location} exceeds {max_chars} characters")
    return normalized


def _safe_output_name(value: Any) -> str:
    name = _text(
        value,
        "output_file",
        max_chars=MAX_OUTPUT_NAME_CHARS,
    )
    if name in {".", ".."} or name.startswith("."):
        raise InputError("output_file must not be hidden or relative")
    if "/" in name or "\\" in name or "\x00" in name or Path(name).name != name:
        raise InputError("output_file must be a filename without path components")
    if Path(name).suffix.lower() != ".pptx":
        raise InputError("output_file must end in .pptx")
    return name


def _table_value(value: Any, location: str) -> str:
    if value is None:
        return ""
    if isinstance(value, bool):
        result = "true" if value else "false"
    elif isinstance(value, (str, int, float)):
        result = str(value).strip()
    else:
        raise InputError(f"{location} must be a scalar value")
    if len(result) > MAX_CELL_CHARS:
        raise InputError(f"{location} exceeds {MAX_CELL_CHARS} characters")
    return result


def validate_outline(raw: Any, output_override: str | None = None) -> dict[str, Any]:
    root = _object(raw, "root")
    _strict_keys(root, ROOT_KEYS, "root")

    title = _text(root.get("title"), "title", max_chars=120)
    subtitle = _text(
        root.get("subtitle"), "subtitle", required=False, max_chars=240
    )
    author = _text(root.get("author"), "author", required=False, max_chars=120)
    output_name = _safe_output_name(
        output_override or root.get("output_file") or "presentation.pptx"
    )

    raw_slides = root.get("slides")
    if not isinstance(raw_slides, list) or not raw_slides:
        raise InputError("slides must be a non-empty array")
    if len(raw_slides) > MAX_SLIDES:
        raise InputError(f"slides exceeds {MAX_SLIDES} items")

    slides: list[dict[str, Any]] = []
    for slide_index, raw_slide in enumerate(raw_slides):
        location = f"slides[{slide_index}]"
        slide = _object(raw_slide, location)
        _strict_keys(slide, SLIDE_KEYS, location)
        normalized: dict[str, Any] = {
            "title": _text(slide.get("title"), f"{location}.title", max_chars=120)
        }

        has_bullets = "bullets" in slide
        has_table = "table" in slide
        if has_bullets and has_table:
            raise InputError(f"{location} cannot contain both bullets and table")

        if has_bullets:
            raw_bullets = slide["bullets"]
            if not isinstance(raw_bullets, list) or not raw_bullets:
                raise InputError(f"{location}.bullets must be a non-empty array")
            if len(raw_bullets) > MAX_BULLETS:
                raise InputError(f"{location}.bullets exceeds {MAX_BULLETS} items")
            bullets: list[dict[str, Any]] = []
            total_chars = 0
            for bullet_index, raw_bullet in enumerate(raw_bullets):
                bullet_location = f"{location}.bullets[{bullet_index}]"
                if isinstance(raw_bullet, str):
                    text = _text(raw_bullet, bullet_location, max_chars=300)
                    level = 0
                else:
                    bullet = _object(raw_bullet, bullet_location)
                    _strict_keys(bullet, BULLET_KEYS, bullet_location)
                    text = _text(
                        bullet.get("text"), f"{bullet_location}.text", max_chars=300
                    )
                    level = bullet.get("level", 0)
                    if isinstance(level, bool) or not isinstance(level, int) or not 0 <= level <= 3:
                        raise InputError(f"{bullet_location}.level must be an integer from 0 to 3")
                total_chars += len(text)
                bullets.append({"text": text, "level": level})
            if total_chars > MAX_BULLET_CHARS:
                raise InputError(
                    f"{location}.bullets exceeds {MAX_BULLET_CHARS} total characters"
                )
            normalized["bullets"] = bullets

        if has_table:
            table = _object(slide["table"], f"{location}.table")
            _strict_keys(table, TABLE_KEYS, f"{location}.table")
            raw_headers = table.get("headers")
            raw_rows = table.get("rows")
            if not isinstance(raw_headers, list) or not raw_headers:
                raise InputError(f"{location}.table.headers must be a non-empty array")
            if len(raw_headers) > MAX_TABLE_COLUMNS:
                raise InputError(
                    f"{location}.table.headers exceeds {MAX_TABLE_COLUMNS} columns"
                )
            headers = [
                _text(value, f"{location}.table.headers[{index}]", max_chars=80)
                for index, value in enumerate(raw_headers)
            ]
            if not isinstance(raw_rows, list) or not raw_rows:
                raise InputError(f"{location}.table.rows must be a non-empty array")
            if len(raw_rows) > MAX_TABLE_ROWS:
                raise InputError(f"{location}.table.rows exceeds {MAX_TABLE_ROWS} rows")
            rows: list[list[str]] = []
            for row_index, raw_row in enumerate(raw_rows):
                if not isinstance(raw_row, list) or len(raw_row) != len(headers):
                    raise InputError(
                        f"{location}.table.rows[{row_index}] must contain {len(headers)} cells"
                    )
                rows.append(
                    [
                        _table_value(
                            value,
                            f"{location}.table.rows[{row_index}][{column_index}]",
                        )
                        for column_index, value in enumerate(raw_row)
                    ]
                )
            normalized["table"] = {"headers": headers, "rows": rows}

        slides.append(normalized)

    return {
        "title": title,
        "subtitle": subtitle,
        "author": author,
        "output_file": output_name,
        "slides": slides,
    }


def _style_title(shape: Any, size: int) -> None:
    paragraph = shape.text_frame.paragraphs[0]
    paragraph.font.name = "Arial"
    paragraph.font.size = Pt(size)
    paragraph.font.bold = True


def build_presentation(outline: dict[str, Any]) -> Presentation:
    presentation = Presentation()
    presentation.slide_width = Inches(13.333)
    presentation.slide_height = Inches(7.5)
    presentation.core_properties.title = outline["title"]
    presentation.core_properties.author = outline["author"] or "WeKnora"

    title_slide = presentation.slides.add_slide(presentation.slide_layouts[0])
    title_slide.shapes.title.text = outline["title"]
    _style_title(title_slide.shapes.title, 54)
    subtitle = title_slide.placeholders[1]
    subtitle.text = outline["subtitle"]
    subtitle.text_frame.paragraphs[0].font.name = "Arial"
    subtitle.text_frame.paragraphs[0].font.size = Pt(24)

    for item in outline["slides"]:
        if "bullets" in item:
            slide = presentation.slides.add_slide(presentation.slide_layouts[1])
            slide.shapes.title.text = item["title"]
            _style_title(slide.shapes.title, 36)
            frame = slide.placeholders[1].text_frame
            frame.clear()
            frame.word_wrap = True
            for index, bullet in enumerate(item["bullets"]):
                paragraph = frame.paragraphs[0] if index == 0 else frame.add_paragraph()
                paragraph.text = bullet["text"]
                paragraph.level = bullet["level"]
                paragraph.font.name = "Arial"
                paragraph.font.size = Pt(20 if bullet["level"] == 0 else 18)
                paragraph.space_after = Pt(10)
        elif "table" in item:
            slide = presentation.slides.add_slide(presentation.slide_layouts[6])
            title_box = slide.shapes.add_textbox(Inches(0.7), Inches(0.35), Inches(11.9), Inches(0.7))
            title_box.text_frame.text = item["title"]
            _style_title(title_box, 36)
            table_data = item["table"]
            rows = len(table_data["rows"]) + 1
            columns = len(table_data["headers"])
            table = slide.shapes.add_table(
                rows,
                columns,
                Inches(0.7),
                Inches(1.35),
                Inches(11.9),
                Inches(5.4),
            ).table
            for column_index, header in enumerate(table_data["headers"]):
                cell = table.cell(0, column_index)
                cell.text = header
                paragraph = cell.text_frame.paragraphs[0]
                paragraph.font.name = "Arial"
                paragraph.font.size = Pt(16)
                paragraph.font.bold = True
                paragraph.alignment = PP_ALIGN.CENTER
            for row_index, row in enumerate(table_data["rows"], start=1):
                for column_index, value in enumerate(row):
                    cell = table.cell(row_index, column_index)
                    cell.text = value
                    paragraph = cell.text_frame.paragraphs[0]
                    paragraph.font.name = "Arial"
                    paragraph.font.size = Pt(16)
        else:
            slide = presentation.slides.add_slide(presentation.slide_layouts[5])
            slide.shapes.title.text = item["title"]
            _style_title(slide.shapes.title, 42)

    return presentation


def _output_directory() -> Path:
    raw = os.environ.get("WEKNORA_SKILL_OUTPUT_DIR", "")
    if not raw:
        raise OutputError("WEKNORA_SKILL_OUTPUT_DIR is not set")
    output_dir = Path(raw)
    try:
        output_dir.mkdir(parents=True, exist_ok=True)
    except OSError as exc:
        raise OutputError(f"cannot create output directory: {exc.strerror or exc}") from exc
    if not output_dir.is_dir():
        raise OutputError("WEKNORA_SKILL_OUTPUT_DIR is not a directory")
    return output_dir


def _temporary_path(output_dir: Path, final_name: str) -> Path:
    descriptor, raw_path = tempfile.mkstemp(
        dir=output_dir,
        prefix=f".{final_name}.",
        suffix=".tmp",
    )
    os.close(descriptor)
    return Path(raw_path)


def _fsync_file(path: Path) -> None:
    with path.open("rb") as handle:
        os.fsync(handle.fileno())


def _write_json_atomic(path: Path, value: dict[str, Any]) -> None:
    temp_path = _temporary_path(path.parent, path.name)
    try:
        with temp_path.open("w", encoding="utf-8", newline="\n") as handle:
            json.dump(value, handle, ensure_ascii=False, indent=2, sort_keys=True)
            handle.write("\n")
            handle.flush()
            os.fsync(handle.fileno())
        os.chmod(temp_path, 0o644)
        os.replace(temp_path, path)
    finally:
        temp_path.unlink(missing_ok=True)


def _sha256_and_size(path: Path) -> tuple[str, int]:
    digest = hashlib.sha256()
    size = 0
    with path.open("rb") as handle:
        while chunk := handle.read(1024 * 1024):
            digest.update(chunk)
            size += len(chunk)
    return digest.hexdigest(), size


def _write_thumbnail_atomic(path: Path) -> None:
    """Write a passive PNG fallback without depending on an office renderer."""
    temp_path = _temporary_path(path.parent, path.name)
    try:
        image = Image.new("RGB", (960, 540), "#0b3b73")
        canvas = ImageDraw.Draw(image)
        canvas.rounded_rectangle((72, 72, 888, 468), radius=28, fill="#ffffff")
        canvas.rectangle((72, 72, 888, 152), fill="#146cc1")
        canvas.text((112, 102), "WeKnora Presentation", fill="#ffffff")
        canvas.text((112, 218), "Read-only preview fallback", fill="#0b3b73")
        canvas.rectangle((112, 292, 650, 310), fill="#b8d8f5")
        canvas.rectangle((112, 338, 780, 356), fill="#d9eafb")
        canvas.rectangle((112, 384, 560, 402), fill="#d9eafb")
        image.save(temp_path, format="PNG", optimize=True)
        _fsync_file(temp_path)
        os.chmod(temp_path, 0o644)
        os.replace(temp_path, path)
    finally:
        temp_path.unlink(missing_ok=True)


def persist_outputs(presentation: Presentation, outline: dict[str, Any]) -> tuple[Path, Path, Path]:
    output_dir = _output_directory()
    output_path = output_dir / outline["output_file"]
    manifest_path = output_dir / f"{output_path.stem}.manifest.json"
    thumbnail_path = output_dir / f"{output_path.stem}.thumbnail.png"
    temp_pptx = _temporary_path(output_dir, output_path.name)
    try:
        presentation.save(str(temp_pptx))
        _fsync_file(temp_pptx)
        os.chmod(temp_pptx, 0o644)
        sha256, size = _sha256_and_size(temp_pptx)
        os.replace(temp_pptx, output_path)
        _write_thumbnail_atomic(thumbnail_path)

        manifest = {
            "kind": "presentation",
            "mime": PPTX_MIME,
            "title": outline["title"],
            "entrypoint": output_path.name,
            "size": size,
            "sha256": sha256,
            "preview": {
                "renderer": "pptx",
                "status": "ready",
                "thumbnail_entrypoint": thumbnail_path.name,
            },
        }
        _write_json_atomic(manifest_path, manifest)
    except OSError as exc:
        raise OutputError(f"cannot write presentation: {exc.strerror or exc}") from exc
    finally:
        temp_pptx.unlink(missing_ok=True)
    return output_path, manifest_path, thumbnail_path


def main(argv: list[str] | None = None) -> int:
    args = parse_args(argv)
    try:
        outline = validate_outline(read_json(args.input), args.output)
        print(f"presentation:validated slides={len(outline['slides'])}")
        presentation = build_presentation(outline)
        output_path, manifest_path, thumbnail_path = persist_outputs(presentation, outline)
        print(f"presentation:wrote entrypoint={output_path.name}")
        print(f"presentation:thumbnail entrypoint={thumbnail_path.name}")
        print(f"presentation:manifest entrypoint={manifest_path.name}")
        return 0
    except InputError as exc:
        fail("invalid_input", str(exc))
    except OutputError as exc:
        fail("output_error", str(exc), exit_code=3)
    except Exception as exc:  # keep skill failures concise and traceback-free
        fail("generation_failed", str(exc), exit_code=3)


if __name__ == "__main__":
    raise SystemExit(main())
