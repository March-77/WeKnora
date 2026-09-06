#!/usr/bin/env python3
"""Executable, source-backed formative practice; never independent efficacy labels.

Attaches metadata through the author API to pages ALREADY generated from uploads.
Does not create Wiki pages or seed document records.
"""
import ast
import json
from pathlib import Path
import urllib.request
import urllib.error
from learning_graph_hello_config import arguments

ROOT = Path(__file__).resolve().parents[1]
OUT = None
KB = None
CONFIG = None

def configure(extra=None):
    global CONFIG, OUT, KB
    CONFIG = arguments(__doc__, extra)
    OUT, KB = CONFIG.output, CONFIG.kb
    return CONFIG

def request(path, method='GET', data=None):
    auth = CONFIG.identity
    req = urllib.request.Request(CONFIG.api+path, method=method,
        headers={'Content-Type':'application/json','Authorization':'Bearer '+auth['token']},
        data=json.dumps(data,ensure_ascii=False).encode() if data is not None else None)
    with urllib.request.urlopen(req,timeout=30) as response: return json.load(response)

def instruments():
    array_code = (CONFIG.inputs/'raw/codes/python/chapter_array_and_linkedlist/array.py').read_text(encoding='utf8')
    ns = {}; exec(compile(array_code,'publisher-array.py','exec'),ns)
    nums=[1,3,2,5,4]; assert nums[2]==2
    ns['insert'](nums,9,1); assert nums==[1,9,3,2,5]
    assert ns['find'](nums,99)==-1
    assert len(ns['extend'](nums,2))==7
    stack=[]
    for n in [1,3,2,5,4]: stack.append(n)
    assert stack[-1]==4 and stack.pop()==4 and len(stack)==4 and stack[-1]==5
    # Same node structure and operations as the selected section. Avoid importing
    # the publisher's whole utilities tree (outside the authorized three sections).
    class ListNode:
        def __init__(self,val): self.val=val; self.next=None
    code=(CONFIG.inputs/'raw/codes/python/chapter_array_and_linkedlist/linked_list.py').read_text(encoding='utf8')
    nodes=ast.parse(code); funcs=[n for n in nodes.body if isinstance(n,ast.FunctionDef)]
    linked={'ListNode':ListNode};exec(compile(ast.Module(body=funcs,type_ignores=[]),'publisher-linked.py','exec'),linked)
    h=ListNode(1);h.next=ListNode(3);h.next.next=ListNode(2)
    linked['insert'](h,ListNode(9));assert h.next.val==9
    linked['remove'](h);assert h.next.val==3
    assert linked['access'](h,2).val==2 and linked['find'](h,3)==1
    return {
      'concept/array': [
        ('index','nums = [1,3,2,5,4]，nums[2] 是多少？',['2','3'],0,'数组：访问元素；Python 索引从 0 开始；执行 nums[2] == 2。'),
        ('insert','教材固定长度 insert(nums,9,1) 后数组是什么？',['[1,9,3,2,5]','[1,9,3,2,5,4]'],0,'数组：插入元素；执行官方 insert 函数核验，尾部元素丢失。'),
        ('find','教材 find 函数找不到 99 时返回什么？',['0','-1'],1,'数组：查找元素；执行官方 find(nums,99) == -1。'),
        ('extend','长度 5 的数组执行 extend(nums,2) 后长度是多少？',['7','5'],0,'数组：扩容数组；执行官方 extend 函数，长度为 7。')],
      'entity/linked-list': [
        ('insert','1→3→2，在头节点后插入 9，头节点的 next 值是什么？',['9','3'],0,'链表：插入节点；执行官方 insert 函数。'),
        ('remove','1→9→3→2，对头节点执行教材 remove 后，头节点 next 值是什么？',['9','3'],1,'链表：删除节点；官方 remove 删除传入节点之后的节点。'),
        ('access','1→3→2，access(head,2) 返回节点值是什么？',['2','3'],0,'链表：访问节点；执行官方 access 函数。'),
        ('find','1→3→2，find(head,3) 返回哪个索引？',['1','2'],0,'链表：查找节点；执行官方 find 函数。')],
      'concept/stack': [
        ('peek','依次入栈 1,3,2,5,4 后，栈顶是什么？',['4','1'],0,'栈：Python 常用操作；执行 stack[-1] == 4。'),
        ('pop','同一栈第一次 pop() 返回什么？',['1','4'],1,'栈：Python 常用操作；执行 stack.pop() == 4。'),
        ('size','上述第一次出栈后，栈内还有多少个元素？',['4','5'],0,'栈：Python 常用操作；执行 len(stack) == 4。'),
        ('next','上述第一次出栈后，新栈顶是什么？',['5','3'],0,'栈：先入后出规则；执行 stack[-1] == 5。')]
    }

def main():
    configure()
    quizzes=instruments()
    pages=request(f'knowledgebase/{KB}/wiki/pages?page_size=100')['pages']
    (OUT/'generated-before-authoring.json').write_text(json.dumps(pages,ensure_ascii=False,indent=2),encoding='utf8')
    report={'classification':'formative process test; code-verified answers; not independent efficacy labels','assertions_passed':12,'pages':[]}
    for slug, questions in quizzes.items():
        original_slug = slug
        slug = {'concept/array':CONFIG.array_slug,'entity/linked-list':CONFIG.linked_slug,'concept/stack':CONFIG.stack_slug}[slug]
        matches=[p for p in pages if p['slug']==slug]; assert len(matches)==1,slug
        page=matches[0]; assert page['source_refs'],slug
        # Resolve the actual uploaded source rather than accepting an arbitrary ref.
        section={'concept/array':'array.md','entity/linked-list':'linked_list.md','concept/stack':'stack.md'}[original_slug]
        docs=request(f'knowledge-bases/{KB}/knowledge')['data']
        if isinstance(docs,dict): docs=docs.get('data',docs.get('items',[]))
        doc=next(d for d in docs if d['file_name']==section)
        assert any(ref.split('|')[0]==doc['id'] for ref in page['source_refs'])
        quiz={'version':'hello-algo-code-v1','questions':[dict(id=q[0],prompt=q[1],options=q[2],answer=q[3],source_ref=doc['id'],rationale=q[4]) for q in questions]}
        meta=page.get('page_metadata') or {}
        meta['learning']={'schema_version':1,'difficulty':2,'prerequisite_slugs':[], 'quiz':quiz,
                          'validation':'Executable publisher examples; formative process material only.'}
        # The section supports array/linked-list implementation dependencies,
        # but these four LIFO questions do not require either implementation.
        # Keep the prerequisite set empty rather than turning chapter order into edges.
        meta['learning']['prerequisite_basis']='本组基础操作练习无已证实先修；教材的实现依赖不扩展为理解 LIFO 的必要条件。'
        updated=request(f'knowledgebase/{KB}/wiki/pages/{slug}','PUT',{'version':page['version'],'page_metadata':meta})
        assert updated['page_metadata']['learning']['quiz']==quiz
        report['pages'].append({'slug':slug,'source_id':doc['id'],'version':updated['version'],'quiz':quiz})
    (OUT/'practice-validation.json').write_text(json.dumps(report,ensure_ascii=False,indent=2),encoding='utf8')
    print('PASS: 12 executable answers; author metadata attached to 3 generated pages.')

if __name__=='__main__':main()
