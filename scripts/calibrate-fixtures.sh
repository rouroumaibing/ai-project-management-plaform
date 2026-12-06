#!/usr/bin/env bash
# fixture 校准：防止「机制通过、指标失真」——确认试点数据仍含预期的矛盾与冲突样本。
set -euo pipefail
cd "$(dirname "$0")/.."
command -v python3 >/dev/null 2>&1 || { echo "FAIL: python3 required" >&2; exit 1; }

python3 - <<'PY'
import json
import pathlib
import sys

root = pathlib.Path('fixtures/project-alpha')
errors = []


def load(name):
    path = root / name
    try:
        return json.loads(path.read_text(encoding='utf-8'))
    except Exception as exc:  # noqa: BLE001 - 校准脚本要如实报出任何解析失败
        errors.append(f'{name}: {exc}')
        return {}


tracker = load('tracker.json')
sheet = load('sheet.json')
identities = load('identities.json')

tracker_rows = tracker.get('records', [])
sheet_rows = sheet.get('records', [])
# 阈值取自当前试点 fixture 的真实形状（tracker 4 / sheet 5）：防止误报，
# 同时仍能发现「fixture 被清空导致 gate 假绿」的漂移。
if len(tracker_rows) < 4:
    errors.append(f'tracker records too few: {len(tracker_rows)}')
if len(sheet_rows) < 4:
    errors.append(f'sheet records too few: {len(sheet_rows)}')

by_ref = {r.get('source_ref'): r for r in tracker_rows}
sheet_by_ref = {r.get('source_ref'): r for r in sheet_rows}
if 'REQ-101' not in by_ref or 'ROW-12' not in sheet_by_ref:
    errors.append('missing contradiction pair REQ-101 / ROW-12')
else:
    if by_ref['REQ-101'].get('title') != sheet_by_ref['ROW-12'].get('title'):
        errors.append('contradiction pair no longer shares a title')

sev = [r.get('ext', {}).get('severity') for r in tracker_rows + sheet_rows]
if sum(1 for s in sev if s in ('S0', 'S1')) < 2:
    errors.append(f'expected at least 2 S0/S1 risks, got {sev}')

alias_rows = [i for i in identities.get('identities', []) if i.get('alias') == '陈七']
if len(alias_rows) < 2 or not any(i.get('state') == 'conflict' for i in alias_rows):
    errors.append('identity conflict sample (陈七) missing')

unmapped = [r for r in sheet_rows if r.get('scope_project') == '__unmapped__']
if not unmapped:
    errors.append('unmapped-record deny sample missing')

if errors:
    print('FIXTURE CALIBRATION FAIL:', file=sys.stderr)
    for e in errors:
        print(' -', e, file=sys.stderr)
    sys.exit(1)
print('FIXTURE CALIBRATION OK: contradiction / identity conflict / unmapped / S0-S1 samples present')
PY
