"""Explicit, local-only configuration for reproducible textbook acceptance.

Authentication files are optional: reviewers can log in interactively instead.
Never prints credentials or stores them in evidence output.
"""
import argparse
import getpass
import json
from pathlib import Path
import urllib.request
import uuid

ROOT = Path(__file__).resolve().parents[1]


def local_path(value):
    path = Path(value)
    path = (ROOT / path).resolve() if not path.is_absolute() else path.resolve()
    if not path.is_relative_to(ROOT):
        raise argparse.ArgumentTypeError('Keep configuration and artifacts inside this worktree')
    return path


def arguments(description, extra=None):
    parser = argparse.ArgumentParser(description=description)
    parser.add_argument('--kb', required=True, type=lambda s: str(uuid.UUID(s)))
    parser.add_argument('--api', default='http://127.0.0.1:18084/api/v1/')
    parser.add_argument('--auth', type=local_path, help='Ignored local JSON login response; optional with --email')
    parser.add_argument('--email', help='Your isolated demo account; password is prompted without echo')
    parser.add_argument('--inputs', type=local_path, default=ROOT / 'demo/textbook')
    parser.add_argument('--output', type=local_path, required=True)
    parser.add_argument('--array-slug', default='concept/array')
    parser.add_argument('--linked-slug', default='entity/linked-list')
    parser.add_argument('--stack-slug', default='concept/stack')
    if extra:
        extra(parser)
    args = parser.parse_args()
    if args.api.rstrip('/') != 'http://127.0.0.1:18084/api/v1':
        parser.error('Acceptance mutations are restricted to the dedicated loopback API on 18084')
    args.api = args.api.rstrip('/') + '/'
    if args.auth:
        args.identity = json.loads(args.auth.read_text(encoding='utf-8'))
    elif args.email:
        payload = json.dumps({'email': args.email, 'password': getpass.getpass('Demo password: ')}).encode()
        req = urllib.request.Request(args.api + 'auth/login', data=payload,
                                     headers={'Content-Type': 'application/json'})
        with urllib.request.urlopen(req, timeout=30) as response:
            args.identity = json.load(response)
    else:
        parser.error('Specify --auth or --email; no private file is assumed')
    if not args.identity.get('token'):
        parser.error('Login response contains no token; log in again')
    args.output.mkdir(parents=True, exist_ok=True)
    return args
