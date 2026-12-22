// Spoken approve/deny for a pending approval. Port of
// desktop/src/shared/approvalVoice.ts: a short, unambiguous final transcript
// ("approve", "yes", "deny", "no", 批准, 拒绝, …) answers the pending request
// through the same single-use confirm path as the Allow/Deny buttons. Longer
// sentences, questions and negated approvals never match, so transcript noise
// cannot authorize a side effect.
//
// Fork addition: Italian phrases ("approva", "sì", "va bene", "nega", "no",
// "annulla", …) are matched too, with the same rules (at most five words,
// questions never match, any deny word wins, an unknown word means no match).
// The Electron shell only knows English and Chinese.

enum VoiceApprovalDecision { allow, deny }

const _zhDenyPhrases = [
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

const _zhAllowKeywords = [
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

const _zhQuestionWords = ['为什么', '怎么', '什么', '哪', '谁', '吗'];

const _enDenyTokens = {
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
};

const _enAllowStrong = {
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
};

const _enAllowFiller = {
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
};

const _enQuestionTokens = {'why', 'what', 'how', 'when', 'where', 'who', 'which', 'is', 'are', 'did'};

// Fork addition: Italian.
const _itQuestionTokens = {
  'perché',
  'perche',
  'cosa',
  'come',
  'quando',
  'dove',
  'chi',
  'quale',
  'quanto',
};

const _itDenyTokens = {
  'no',
  'non',
  'nega',
  'nego',
  'negato',
  'rifiuta',
  'rifiuto',
  'rifiutato',
  'rifiutare',
  'negare',
  'annullare',
  'annulla',
  'annullato',
  'ferma',
  'fermati',
  'stop',
  'blocca',
  'bloccato',
};

const _itAllowStrong = {
  'sì',
  'si',
  'ok',
  'okay',
  'approva',
  'approvo',
  'approvato',
  'accetta',
  'accetto',
  'accettato',
  'autorizza',
  'autorizzo',
  'autorizzato',
  'permetti',
  'permetto',
  'prosegui',
  'consenti',
  'consento',
  'conferma',
  'confermo',
  'confermato',
  'procedi',
  'continua',
  'vai',
  'certo',
  'esegui',
  // Infinitives, so "non approvare" is a denial rather than no match.
  'approvare',
  'accettare',
  'autorizzare',
  'proseguire',
  'confermare',
  'consentire',
  'procedere',
  'continuare',
  'eseguire',
};

const _itAllowFiller = {
  'lo',
  'la',
  'il',
  'pure',
  'fallo',
  'farlo',
  'fai',
  'adesso',
  'ora',
  'per',
  'favore',
  'va',
  'bene',
  'd',
  'accordo',
  'l',
  'azione',
  'questa',
  'operazione',
  'grazie',
};

final _han = RegExp(r'[\u3400-\u9fff]');
final _letterOrNumber = RegExp(r'[\p{L}\p{N}]', unicode: true);
final _whitespace = RegExp(r'\s+');
final _zhTrailingParticles = RegExp(r'[吧啊呀呢哦嘛]+$');

String _normalizeVoiceText(String text) {
  final out = StringBuffer();
  for (final rune in text.runes) {
    final ch = String.fromCharCode(rune);
    out.write(_letterOrNumber.hasMatch(ch) ? ch : ' ');
  }
  return out.toString().trim().split(_whitespace).where((part) => part.isNotEmpty).join(' ');
}

VoiceApprovalDecision? _parseChinese(String text) {
  var compact = _normalizeVoiceText(text).replaceAll(' ', '');
  compact = compact.replaceAll(_zhTrailingParticles, '');
  if (compact.isEmpty) return null;
  if (_zhQuestionWords.any(compact.contains)) return null;
  if (_zhDenyPhrases.any(compact.contains)) return VoiceApprovalDecision.deny;
  if (compact == '不') return VoiceApprovalDecision.deny;
  if (compact == '好' || compact == '行' || compact == '是') return VoiceApprovalDecision.allow;
  if (compact.runes.length > 10) return null;
  if (_zhAllowKeywords.any(compact.contains)) return VoiceApprovalDecision.allow;
  return null;
}

List<String> _tokens(String text) =>
    _normalizeVoiceText(text).split(' ').where((token) => token.isNotEmpty).toList();

VoiceApprovalDecision? _parseEnglish(String text) {
  final tokens = _tokens(text);
  if (tokens.isEmpty || tokens.length > 5) return null;
  if (tokens.any(_enQuestionTokens.contains)) return null;
  var hasDeny = false;
  var hasStrongAllow = false;
  for (final token in tokens) {
    if (_enDenyTokens.contains(token)) {
      hasDeny = true;
      continue;
    }
    if (_enAllowStrong.contains(token)) {
      hasStrongAllow = true;
      continue;
    }
    if (!_enAllowFiller.contains(token)) return null;
  }
  if (hasDeny) return VoiceApprovalDecision.deny;
  if (hasStrongAllow) return VoiceApprovalDecision.allow;
  if (tokens.length == 2 &&
      ((tokens[0] == 'go' && tokens[1] == 'ahead') || (tokens[0] == 'do' && tokens[1] == 'it'))) {
    return VoiceApprovalDecision.allow;
  }
  return null;
}

/// Fork addition: the Italian counterpart of [_parseEnglish].
VoiceApprovalDecision? _parseItalian(String text) {
  final tokens = _tokens(text);
  if (tokens.isEmpty || tokens.length > 5) return null;
  if (tokens.any(_itQuestionTokens.contains)) return null;
  var hasDeny = false;
  var hasStrongAllow = false;
  for (final token in tokens) {
    if (_itDenyTokens.contains(token)) {
      hasDeny = true;
      continue;
    }
    if (_itAllowStrong.contains(token)) {
      hasStrongAllow = true;
      continue;
    }
    if (!_itAllowFiller.contains(token)) return null;
  }
  if (hasDeny) return VoiceApprovalDecision.deny;
  if (hasStrongAllow) return VoiceApprovalDecision.allow;
  final phrase = tokens.join(' ');
  if (phrase == 'va bene' || phrase == 'd accordo') return VoiceApprovalDecision.allow;
  return null;
}

/// Recognizes a short spoken approval or denial for the pending approval
/// request, or null when [transcript] is anything else.
VoiceApprovalDecision? parseVoiceApproval(String transcript) {
  var cleaned = transcript.trim().toLowerCase();
  if (cleaned.isEmpty) return null;
  cleaned = cleaned
      .replaceAll("don't", 'dont')
      .replaceAll("doesn't", 'doesnt')
      .replaceAll("won't", 'wont')
      .replaceAll("can't", 'cant')
      .replaceAll("isn't", 'isnt')
      .replaceAll("aren't", 'arent');
  if (_han.hasMatch(cleaned)) return _parseChinese(cleaned);
  return _parseEnglish(cleaned) ?? _parseItalian(cleaned);
}
