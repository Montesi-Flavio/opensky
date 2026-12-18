export type VoiceApprovalDecision = 'allow' | 'deny';

const ZH_DENY_PHRASES = [
  '不批准',
  '不允许',
  '不同意',
  '不可以',
  '不要执行',
  '不要',
  '不行',
  '拒绝执行',
  '拒绝',
  '取消操作',
  '取消',
  '停止执行',
  '停止',
  '不通过',
  '不准',
  '禁止',
  '算了',
  '否',
  '别',
];

const ZH_ALLOW_KEYWORDS = [
  '批准',
  '允许',
  '确认',
  '同意',
  '可以',
  '好的',
  '继续',
  '执行',
  '通过',
  '没问题',
  '是的',
];

const ZH_QUESTION_WORDS = ['为什么', '怎么', '什么', '哪', '谁', '吗'];

const EN_DENY_TOKENS = new Set([
  'no',
  'nope',
  'not',
  'never',
  'dont',
  'deny',
  'denied',
  'reject',
  'rejected',
  'cancel',
  'canceled',
  'cancelled',
  'stop',
  'abort',
  'decline',
  'declined',
  'block',
  'blocked',
]);

const EN_ALLOW_STRONG = new Set([
  'yes',
  'yeah',
  'yep',
  'ok',
  'okay',
  'sure',
  'approve',
  'approved',
  'allow',
  'allowed',
  'confirm',
  'confirmed',
  'proceed',
  'continue',
  'accept',
  'accepted',
]);

const EN_ALLOW_FILLER = new Set([
  'i',
  'it',
  'this',
  'that',
  'the',
  'action',
  'click',
  'please',
  'now',
  'do',
  'go',
  'ahead',
]);

const EN_QUESTION_TOKENS = new Set([
  'why',
  'what',
  'how',
  'when',
  'where',
  'who',
  'which',
  'is',
  'are',
  'did',
]);

function isHan(text: string): boolean {
  return /[\u3400-\u9fff]/.test(text);
}

function normalizeVoiceText(text: string): string {
  let out = '';
  for (const ch of text) {
    if (/[\p{L}\p{N}]/u.test(ch)) {
      out += ch;
    } else {
      out += ' ';
    }
  }
  return out.trim().split(/\s+/).filter(Boolean).join(' ');
}

function parseChineseVoiceDecision(text: string): VoiceApprovalDecision | null {
  let compact = normalizeVoiceText(text).replace(/ /g, '');
  compact = compact.replace(/[吧啊呀呢哦嘛]+$/u, '');
  if (!compact) {
    return null;
  }
  if (ZH_QUESTION_WORDS.some((word) => compact.includes(word))) {
    return null;
  }
  if (ZH_DENY_PHRASES.some((phrase) => compact.includes(phrase))) {
    return 'deny';
  }
  if (compact === '不') {
    return 'deny';
  }
  if (compact === '好' || compact === '行' || compact === '是') {
    return 'allow';
  }
  if ([...compact].length > 10) {
    return null;
  }
  if (ZH_ALLOW_KEYWORDS.some((word) => compact.includes(word))) {
    return 'allow';
  }
  return null;
}

function parseEnglishVoiceDecision(text: string): VoiceApprovalDecision | null {
  const tokens = normalizeVoiceText(text).split(' ').filter(Boolean);
  if (tokens.length === 0 || tokens.length > 5) {
    return null;
  }
  if (tokens.some((token) => EN_QUESTION_TOKENS.has(token))) {
    return null;
  }
  let hasDeny = false;
  let hasStrongAllow = false;
  for (const token of tokens) {
    if (EN_DENY_TOKENS.has(token)) {
      hasDeny = true;
      continue;
    }
    if (EN_ALLOW_STRONG.has(token)) {
      hasStrongAllow = true;
      continue;
    }
    if (!EN_ALLOW_FILLER.has(token)) {
      return null;
    }
  }
  if (hasDeny) {
    return 'deny';
  }
  if (hasStrongAllow) {
    return 'allow';
  }
  if (
    tokens.length === 2 &&
    ((tokens[0] === 'go' && tokens[1] === 'ahead') ||
      (tokens[0] === 'do' && tokens[1] === 'it'))
  ) {
    return 'allow';
  }
  return null;
}

/**
 * Deterministically recognizes a short spoken approval/denial for the pending
 * approval request. Unrelated speech, questions and negated approvals do not
 * match, so transcript noise cannot authorize a side effect.
 */
export function parseVoiceApproval(transcript: string): VoiceApprovalDecision | null {
  let cleaned = transcript.trim().toLowerCase();
  if (!cleaned) {
    return null;
  }
  cleaned = cleaned
    .replace(/don't/g, 'dont')
    .replace(/doesn't/g, 'doesnt')
    .replace(/won't/g, 'wont')
    .replace(/can't/g, 'cant')
    .replace(/isn't/g, 'isnt')
    .replace(/aren't/g, 'arent');
  if (isHan(cleaned)) {
    return parseChineseVoiceDecision(cleaned);
  }
  return parseEnglishVoiceDecision(cleaned);
}
