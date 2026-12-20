import test from 'node:test';
import assert from 'node:assert/strict';
import {
  classifyOverlayResult,
  formatKeycap,
  overlayActionKindForTool,
  overlayActionLabel,
} from '../src/shared/actionVisuals';
import { describeApprovalAction } from '../src/shared/runModel';
import type { LiveEvent } from '../src/shared/rpc';

test('tool names map to overlay action kinds', () => {
  assert.equal(overlayActionKindForTool('click'), 'click');
  assert.equal(overlayActionKindForTool(' scroll '), 'scroll');
  assert.equal(overlayActionKindForTool('drag'), 'drag');
  assert.equal(overlayActionKindForTool('type'), 'type');
  assert.equal(overlayActionKindForTool('press'), 'press');
  assert.equal(overlayActionKindForTool('open_url'), 'open');
  assert.equal(overlayActionKindForTool('open_app'), 'open');
  assert.equal(overlayActionKindForTool('observe'), null);
  assert.equal(overlayActionKindForTool(undefined), null);
});

test('overlay action labels reuse localized approval wording', () => {
  const args = { direction: 'down', amount: 3 };
  assert.equal(
    overlayActionLabel('scroll', args, { amount: 3 }, 'zh-CN', describeApprovalAction),
    '向下滚动 · 3 格',
  );
  assert.equal(
    overlayActionLabel('scroll', args, { amount: 3 }, 'en', describeApprovalAction),
    'Scroll down · 3 notches',
  );
  assert.equal(
    overlayActionLabel('click', { target: { point: { x: 1, y: 2 } } }, {}, 'zh-CN', describeApprovalAction),
    '点击',
  );
  assert.equal(
    overlayActionLabel(
      'press',
      { keys: ['ctrl', 'c'] },
      {},
      'en',
      describeApprovalAction,
    ),
    'Press Ctrl+C',
  );
});

test('tool results classify into overlay outcomes', () => {
  const base: LiveEvent = { type: 'tool_result' };
  assert.deepEqual(classifyOverlayResult({ ...base, ok: true }, 'en'), {
    outcome: 'success',
    label: 'Done',
  });
  assert.deepEqual(
    classifyOverlayResult(
      {
        ...base,
        ok: true,
        verdict: { kind: 'contradicted', source: 'os', reason: 'no change', elapsedMs: 1 },
      },
      'zh-CN',
    ),
    { outcome: 'warning', label: '未确认 · 画面未变化' },
  );
  assert.deepEqual(
    classifyOverlayResult({ ...base, ok: false, status: 'rejected', error: 'approval denied: no' }, 'en'),
    { outcome: 'error', label: 'Not approved' },
  );
  assert.deepEqual(
    classifyOverlayResult(
      { ...base, ok: false, status: 'rejected', error: 'stale observation: screen changed' },
      'zh-CN',
    ),
    { outcome: 'error', label: '未执行 · 画面已变化' },
  );
  assert.deepEqual(
    classifyOverlayResult({ ...base, ok: false, status: 'cancelled', error: 'cancelled: interrupted' }, 'en'),
    { outcome: 'cancelled', label: 'Cancelled' },
  );
  assert.deepEqual(
    classifyOverlayResult(
      {
        ...base,
        ok: false,
        status: 'cancelled',
        error: "cancelled: user took over input; stop and wait for the user's next instruction",
      },
      'en',
    ),
    { outcome: 'takeover', label: 'You took over' },
  );
  assert.deepEqual(
    classifyOverlayResult(
      {
        ...base,
        ok: false,
        status: 'cancelled',
        error: "cancelled: user took over input; stop and wait for the user's next instruction",
      },
      'zh-CN',
    ),
    { outcome: 'takeover', label: '已由你接管' },
  );
  assert.deepEqual(
    classifyOverlayResult({ ...base, ok: false, status: 'failed', error: 'boom' }, 'en'),
    { outcome: 'error', label: 'Failed' },
  );
});

test('keycaps format normalized key names', () => {
  assert.equal(formatKeycap('ctrl'), 'Ctrl');
  assert.equal(formatKeycap(' C '), 'C');
  assert.equal(formatKeycap('escape'), 'Esc');
  assert.equal(formatKeycap('down'), '↓');
  assert.equal(formatKeycap('enter'), 'Enter');
  assert.equal(formatKeycap(''), '');
});
