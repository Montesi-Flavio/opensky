import test from 'node:test';
import assert from 'node:assert/strict';
import { parseVoiceApproval } from '../src/shared/approvalVoice';

test('voice approval accepts short allow phrases', () => {
  for (const text of [
    'approve',
    'Approve it',
    'yes',
    'yes please',
    'ok',
    'okay',
    'confirm',
    'go ahead',
    'do it',
    'approve this click',
    '请批准',
    '批准',
    '批准吧',
    '确认',
    '可以',
    '好的',
    '允许执行',
    '同意',
    '继续',
    '没问题',
  ]) {
    assert.equal(parseVoiceApproval(text), 'allow', text);
  }
});

test('voice approval accepts short deny phrases', () => {
  for (const text of [
    'deny',
    'Deny it',
    'no',
    'nope',
    'cancel',
    'stop',
    "don't",
    'do not',
    'not approve',
    'reject this action',
    '拒绝',
    '取消',
    '不要',
    '不批准',
    '不允许',
    '不同意',
    '不可以',
    '不行',
    '停止',
    '不',
    '取消操作',
    '算了',
  ]) {
    assert.equal(parseVoiceApproval(text), 'deny', text);
  }
});

test('voice approval ignores unrelated speech and questions', () => {
  for (const text of [
    '',
    'scroll the page down to the bottom',
    'why did you approve this',
    'why approve',
    'I mean scroll down',
    'no, I mean scroll down',
    '为什么批准',
    '我在看屏幕',
    'please scroll down now',
  ]) {
    assert.equal(parseVoiceApproval(text), null, text);
  }
});
