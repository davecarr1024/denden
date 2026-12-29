"""Check the repository's public alignment example offline and print a review plan."""
import argparse
import json
import os
from pathlib import Path
import re
import subprocess

REPO = Path(__file__).resolve().parents[2]
EDGES = ('requires', 'supports', 'challenges')


def unique(pairs):
    result = dict(pairs)
    if len(result) != len(pairs):
        raise ValueError('duplicate JSON key')
    return result


def parse(path):
    blocks = re.findall(r'^```json\n(.*?)^```$', path.read_text(), re.S | re.M)
    if len(blocks) != 1:
        raise ValueError('expected one JSON block')
    data = json.loads(blocks[0], object_pairs_hook=unique)
    if data['schema'] != 1 or not re.fullmatch('[0-9a-f]{40}', data['source_revision']):
        raise ValueError('invalid schema or revision')
    return data


def graph(data):
    nodes = data['nodes']
    edges = {key: {target for rel in EDGES for target in node.get(rel, [])}
             for key, node in nodes.items()}
    seen = set()
    todo = [data['root']]
    while todo:
        key = todo.pop()
        if key not in edges:
            raise ValueError(f'unknown dependency {key}')
        if key not in seen:
            seen.add(key)
            todo.extend(edges[key])
    if seen != set(edges):
        raise ValueError('unreachable node')
    return edges


def plan(data, changed=()):
    edges = graph(data)
    need = set(changed) if changed else set(edges)
    if not need <= edges.keys():
        raise ValueError('unknown changed key')
    batches = []
    done = set()
    while len(done) < len(edges):
        ready = sorted(k for k, deps in edges.items() if k not in done and deps <= done)
        if not ready:
            raise ValueError('cycle')
        for key in ready:
            if edges[key] & need:
                need.add(key)
        done.update(ready)
        batch = sorted(need.intersection(ready))
        if batch:
            batches.append(batch)
    return batches


def locate(text, section, quote):
    heading = None
    lines = []
    for number, line in enumerate(text.splitlines(), 1):
        if re.match(r'^#+ ', line):
            heading = re.sub(r'[^a-z0-9 -]', '', line.lstrip('# ').lower()).replace(' ', '-')
        if heading == section and quote in line:
            lines.append(number)
    if len(lines) != 1:
        raise ValueError(f'{section} has {len(lines)} matches')
    return lines[0]


def validate(repo, data):
    revision = data['source_revision']
    loaded = {}
    result = {}
    for key, node in data['nodes'].items():
        source, section = node['source'].split('#')
        for filename in [source, *node.get('watch', [])]:
            if not re.fullmatch(r'(docs|internal)/[A-Za-z0-9_./-]+', filename) or '..' in filename:
                raise ValueError('invalid source')
            if filename not in loaded:
                loaded[filename] = subprocess.check_output(
                    ['git', '-C', str(repo), 'cat-file', 'blob', revision + ':' + filename],
                    env=dict(os.environ, GIT_NO_LAZY_FETCH='1')).decode()
        try:
            line = locate(loaded[source], section, node['quote'])
        except ValueError as exc:
            raise ValueError(f'{key}: {exc}') from exc
        result[key] = f'{source}:{line}'
    return result


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('changed', nargs='*')
    args = parser.parse_args()
    data = parse(REPO / 'docs/alignment.md')
    batches = plan(data, args.changed)
    locations = validate(REPO, data)
    print(json.dumps(dict(revision=data['source_revision'], sources=locations, batches=batches), indent=2))
