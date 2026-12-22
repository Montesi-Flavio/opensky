import 'package:flutter_test/flutter_test.dart';
import 'package:icode_dive_desktop/src/approval_voice.dart';

// Port of desktop/tests/approvalVoice.test.ts, plus the fork's Italian phrases.
void main() {
  test('voice approval accepts short allow phrases', () {
    for (final text in [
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
      expect(parseVoiceApproval(text), VoiceApprovalDecision.allow, reason: text);
    }
  });

  test('voice approval accepts short deny phrases', () {
    for (final text in [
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
      expect(parseVoiceApproval(text), VoiceApprovalDecision.deny, reason: text);
    }
  });

  test('voice approval ignores unrelated speech and questions', () {
    for (final text in [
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
      expect(parseVoiceApproval(text), isNull, reason: text);
    }
  });

  group('Italian (fork addition)', () {
    test('accepts short allow phrases', () {
      for (final text in [
        'sì',
        'Sì.',
        'approva',
        'Approva pure',
        'va bene',
        'Va bene!',
        "d'accordo",
        'ok procedi',
        'conferma',
        'procedi pure',
        'accetta',
        'Accetto.',
        "conferma l'azione",
        'sì, autorizzo',
        'sì grazie',
      ]) {
        expect(parseVoiceApproval(text), VoiceApprovalDecision.allow, reason: text);
      }
    });

    test('accepts short deny phrases', () {
      for (final text in ['no', 'No.', 'non approvare', 'annulla', 'nega', 'rifiuta', 'non farlo', 'ferma', 'non accettare', 'no grazie']) {
        expect(parseVoiceApproval(text), VoiceApprovalDecision.deny, reason: text);
      }
    });

    test('ignores questions, requests and long sentences', () {
      for (final text in [
        'perché?',
        'perché approvi',
        'cosa fa questo',
        'apri il file per favore',
        'sì però prima scorri la pagina fino in fondo',
        "l'azione",
        'grazie',
        'va',
        'bene',
      ]) {
        expect(parseVoiceApproval(text), isNull, reason: text);
      }
    });
  });
}
