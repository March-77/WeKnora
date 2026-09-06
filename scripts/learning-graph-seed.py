#!/usr/bin/env python3
"""Seed only an EMPTY KB in the isolated prototype database; no model calls."""
import argparse
import importlib.util
import json
import subprocess
import uuid
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location('lg_lifecycle', ROOT / 'scripts/learning-graph.py')
lg = importlib.util.module_from_spec(spec)
spec.loader.exec_module(lg)

def literal(value):
    return "'" + str(value).replace("'", "''") + "'"

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--kb', required=True, type=uuid.UUID)
    args = parser.parse_args()
    if not lg.ENV.exists():
        raise SystemExit('Prepare and start the isolated prototype first.')
    kb = str(args.kb)
    pages = json.loads((ROOT / 'demo/learning-pages.json').read_text(encoding='utf-8'))['pages']
    sql = [f"""BEGIN;
DO $$ BEGIN
 IF current_database() <> 'weknora_learning_graph' THEN RAISE EXCEPTION 'wrong database'; END IF;
 IF NOT EXISTS (SELECT 1 FROM knowledge_bases WHERE id = '{kb}' AND deleted_at IS NULL) THEN RAISE EXCEPTION 'create an empty knowledge base in the UI first'; END IF;
 IF EXISTS (SELECT 1 FROM wiki_pages WHERE knowledge_base_id = '{kb}') OR EXISTS (SELECT 1 FROM knowledges WHERE knowledge_base_id = '{kb}') THEN RAISE EXCEPTION 'refusing to modify a nonempty KB'; END IF;
END $$;
UPDATE knowledge_bases SET indexing_strategy = '{{"wiki_enabled":true,"vector_enabled":false,"keyword_enabled":false,"graph_enabled":false}}'::jsonb,
 wiki_config = '{{"auto_ingest":false}}'::jsonb WHERE id = '{kb}';"""]
    for page in pages:
        source_id = str(uuid.uuid4())
        refs = json.dumps([source_id + '|' + page['title']], ensure_ascii=False)
        metadata = page['learning']
        for question in metadata.get('quiz', {}).get('questions', []):
            question['source_ref'] = source_id
        manual = json.dumps({'content': page['content'], 'format': 'markdown', 'status': 'publish', 'version': 1}, ensure_ascii=False)
        sql.append(f"INSERT INTO knowledges (id,tenant_id,knowledge_base_id,type,title,source,parse_status,metadata) SELECT {literal(source_id)},tenant_id,id,'manual',{literal(page['title'])},'manual','completed',{literal(manual)}::jsonb FROM knowledge_bases WHERE id='{kb}';")
        values = [str(uuid.uuid4()), page['slug'], page['title'], page['content'], page['summary'], refs,
                  json.dumps(page['in_links']), json.dumps(page['out_links']), json.dumps({'learning': metadata}, ensure_ascii=False)]
        v = [literal(value) for value in values]
        sql.append(f"INSERT INTO wiki_pages (id,tenant_id,knowledge_base_id,slug,title,page_type,status,content,summary,source_refs,in_links,out_links,page_metadata) SELECT {v[0]},tenant_id,id,{v[1]},{v[2]},'concept','published',{v[3]},{v[4]},{v[5]}::jsonb,{v[6]}::jsonb,{v[7]}::jsonb,{v[8]}::jsonb FROM knowledge_bases WHERE id='{kb}';")
    sql.append('COMMIT;')
    # SQL travels through stdin to fixed docker/DB targets; no shell interpolation.
    subprocess.run([str(x) for x in lg.compose('exec', '-T', 'postgres', 'psql', '-U', 'learning_graph', '-d', 'weknora_learning_graph', '-v', 'ON_ERROR_STOP=1')], input='\n'.join(sql), text=True, encoding='utf-8', check=True)
    print('Seeded authored demo pages. Refresh Wiki; no learning evidence or validation result was fabricated.')

if __name__ == '__main__':
    main()
