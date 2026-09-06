#!/usr/bin/env python3
"""Download only three authorized Hello Algo sections at an immutable revision."""
import ast
import argparse
import hashlib
import json
from pathlib import Path
import re
import textwrap
import urllib.request
from datetime import datetime, timezone

ROOT = Path(__file__).resolve().parents[1]
OUT = ROOT / '.local/learning-graph/hello-algo'
REV = '28c1e74c1d3594fca7cc41b78a6bd18b700c5ce9'
SECTIONS = [('chapter_array_and_linkedlist', 'array'),
            ('chapter_array_and_linkedlist', 'linked_list'),
            ('chapter_stack_and_queue', 'stack')]

def main():
    global OUT
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--output', type=Path, required=True, help='New directory in this worktree; existing evidence is never overwritten')
    args = parser.parse_args()
    OUT = args.output.resolve()
    if not OUT.is_relative_to(ROOT):
        parser.error('Output must stay inside this worktree')
    if (OUT / 'manifest.json').exists():
        parser.error('Existing manifest: reuse the fixed inputs or choose a new output directory')
    OUT.mkdir(parents=True, exist_ok=True)
    manifest = {'revision': REV, 'downloaded_at': datetime.now(timezone.utc).isoformat(),
                'author': '陈振宇 (krahets) 与 Hello 算法贡献者',
                'license': 'CC BY-NC-SA 4.0', 'files': [], 'sections': [],
                'steps': ['Official immutable GitHub source; website download returned HTTP 429.',
                          'Keep exactly the three section bodies; retain Python tabs only.',
                          'Expand src directives from referenced Python AST functions/classes.',
                          'Remove interactive visualization URLs; retain section illustrations locally.',
                          'Use immutable publisher image URLs in uploadable Markdown; keep local image copies and hashes.',
                          'Normalize indentation and preserve attribution and license in each input.']}
    def fetch(path):
        target = OUT / 'raw' / path
        url = f'https://raw.githubusercontent.com/krahets/hello-algo/{REV}/{path}'
        if not target.exists():
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(urllib.request.urlopen(url, timeout=45).read())
        blob = target.read_bytes()
        manifest['files'].append({'path': target.relative_to(OUT).as_posix(), 'url': url,
                                  'sha256': hashlib.sha256(blob).hexdigest()})
        return blob
    fetch('LICENSE')
    for chapter, section in SECTIONS:
        raw = fetch(f'docs/{chapter}/{section}.md').decode()
        # MkDocs language tabs contain indented bodies until the next root block.
        lines = raw.splitlines(keepends=True)
        keep = []; i = 0
        while i < len(lines):
            line = lines[i]
            if line.startswith('=== ') or line.startswith('??? pythontutor'):
                python = line.strip() == '=== "Python"'
                i += 1; block = []
                while i < len(lines) and (not lines[i].strip() or lines[i].startswith('    ')):
                    block.append(lines[i]); i += 1
                if python: keep.append(textwrap.dedent(''.join(block)))
            else:
                keep.append(line); i += 1
        text = ''.join(keep)
        def expand(match):
            file, cls, func = re.search(r'\[file\]\{(.*?)\}-\[class\]\{(.*?)\}-\[func\]\{(.*?)\}', match[1]).groups()
            code = fetch(f'codes/python/{chapter}/{file}.py').decode()
            wanted = (func or cls).replace('_', '').lower()
            nodes = [n for n in ast.walk(ast.parse(code)) if isinstance(n, (ast.FunctionDef, ast.ClassDef)) and n.name.replace('_','').lower() == wanted]
            assert len(nodes) == 1, (file, cls, func)
            node = nodes[0]
            snippet = textwrap.dedent('\n'.join(code.splitlines()[node.lineno-1:node.end_lineno]))
            return f'```python\n{snippet}\n```'
        text = re.sub(r'```src\s*(.*?)```', expand, text, flags=re.S)
        def picture(match):
            alt, path = match.groups()
            fetch(f'docs/{chapter}/{path}')
            return f'![{alt}](https://raw.githubusercontent.com/krahets/hello-algo/{REV}/docs/{chapter}/{path})'
        text = re.sub(r'!\[(.*?)\]\((.*?)\)', picture, text)
        source = f'https://www.hello-algo.com/{chapter}/{section}/'
        notice = (f'> 作者：陈振宇（krahets）与 Hello 算法贡献者。出处：《Hello 算法》[本节]({source})。\n'
                  f'> 许可：[CC BY-NC-SA 4.0](https://creativecommons.org/licenses/by-nc-sa/4.0/)。\n'
                  f'> 来源版本：{REV}；整理时间：{manifest["downloaded_at"]}。仅保留本节正文、插图及 Python 示例，展开代码引用并移除其他语言和交互链接。\n\n')
        text = notice + text
        target = OUT / (section + '.md'); target.write_text(text, encoding='utf-8')
        manifest['sections'].append({'file':target.name,'source':source,'sha256':hashlib.sha256(target.read_bytes()).hexdigest()})
    (OUT/'manifest.json').write_text(json.dumps(manifest,ensure_ascii=False,indent=2)+'\n',encoding='utf-8')
    print(json.dumps({'revision':REV,'sections':manifest['sections'],'downloaded_files':len(manifest['files'])},ensure_ascii=False))

if __name__ == '__main__': main()
