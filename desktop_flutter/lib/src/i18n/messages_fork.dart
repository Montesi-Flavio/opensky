// Messages for features only this fork has (the experimental Claude provider,
// the Italian UI, typed turns from the Dive orb's menu).
// They are not in the Electron catalogs, so tool/gen_i18n.mjs does not touch
// this file; i18n.dart merges it over the generated catalogs. Keys that also
// exist upstream (e.g. settings.mockNoCreds) override the upstream text.

const Map<String, String> forkMessagesEn = {
  'flutter.onboarding.micPermissionDenied': 'permission denied',
  'flutter.onboarding.micNoInputDevice': 'no input device found',
  'flutter.onboarding.micCheckTimedOut': 'microphone check timed out',
  'flutter.bar.menu.type': 'Type a message',
  'settings.about.languageIt': 'Italiano',
  'provider.summary.claude': 'Anthropic Console · API key · turn-based, voice via local Whisper',
  'settings.mockNoCreds':
      'No credentials are needed for Mock Live. Select Qwen, Gemini or Claude when you are ready to connect a real model.',
  'onboarding.model.claudeHint':
      'Create an API key in the Claude Console. Claude is turn-based and replies in text; for voice input set ICODE_DIVE_WHISPER_BIN and ICODE_DIVE_WHISPER_MODEL to a local whisper.cpp.',
  'settings.model.claudeStep1': 'Open the Claude Console, create an API key, and copy it. Paste it below.',
  'settings.model.claudeStep2Prefix': 'Claude is ',
  'settings.model.claudeStep2Strong': 'turn-based',
  'settings.model.claudeStep2Suffix': ': it sees a screenshot with each turn and replies in text (no spoken replies).',
  'settings.model.claudeStep3Prefix': 'For voice input, set ',
  'settings.model.claudeStep3And': ' and ',
  'settings.model.claudeStep3Suffix': ' to a local whisper.cpp; otherwise type in the Dive Bar.',
};

const Map<String, String> forkMessagesZhCn = {
  'flutter.onboarding.micPermissionDenied': '权限被拒绝',
  'flutter.onboarding.micNoInputDevice': '未找到输入设备',
  'flutter.onboarding.micCheckTimedOut': '麦克风检查超时',
  'flutter.bar.menu.type': '输入消息',
  'settings.about.languageIt': 'Italiano',
  'provider.summary.claude': 'Anthropic Console · API 密钥 · 轮流对话，语音经本地 Whisper',
  'settings.mockNoCreds': 'Mock Live 无需任何凭据。准备好连接真实模型时，请选择 Qwen、Gemini 或 Claude。',
  'onboarding.model.claudeHint':
      '在 Claude Console 中创建 API 密钥。Claude 为轮流对话模式，以文字回复；如需语音输入，请将 ICODE_DIVE_WHISPER_BIN 和 ICODE_DIVE_WHISPER_MODEL 指向本地 whisper.cpp。',
  'settings.model.claudeStep1': '打开 Claude Console，创建并复制 API 密钥，然后粘贴到下方。',
  'settings.model.claudeStep2Prefix': 'Claude 采用',
  'settings.model.claudeStep2Strong': '轮流对话',
  'settings.model.claudeStep2Suffix': '模式：每轮都会看到一张截图，并以文字回复（不支持语音回复）。',
  'settings.model.claudeStep3Prefix': '如需语音输入，请将 ',
  'settings.model.claudeStep3And': ' 和 ',
  'settings.model.claudeStep3Suffix': ' 指向本地 whisper.cpp；否则请在 Dive Bar 中输入文字。',
};

const Map<String, String> forkMessagesIt = {
  'flutter.onboarding.micPermissionDenied': 'permesso negato',
  'flutter.onboarding.micNoInputDevice': 'nessun dispositivo di input trovato',
  'flutter.onboarding.micCheckTimedOut': 'verifica del microfono scaduta',
  'flutter.bar.menu.type': 'Scrivi un messaggio',
  'settings.about.languageIt': 'Italiano',
  'provider.summary.claude': 'Anthropic Console · chiave API · a turni, voce con Whisper locale',
  'settings.mockNoCreds':
      'Mock Live non richiede credenziali. Seleziona Qwen, Gemini o Claude quando vuoi collegare un modello reale.',
  'onboarding.model.claudeHint':
      'Crea una chiave API nella Claude Console. Claude funziona a turni e risponde per iscritto; per l\'input vocale imposta ICODE_DIVE_WHISPER_BIN e ICODE_DIVE_WHISPER_MODEL su un whisper.cpp locale.',
  'settings.model.claudeStep1': 'Apri la Claude Console, crea una chiave API e copiala. Incollala qui sotto.',
  'settings.model.claudeStep2Prefix': 'Claude funziona ',
  'settings.model.claudeStep2Strong': 'a turni',
  'settings.model.claudeStep2Suffix': ': a ogni turno vede uno screenshot e risponde per iscritto (niente risposte vocali).',
  'settings.model.claudeStep3Prefix': 'Per l\'input vocale imposta ',
  'settings.model.claudeStep3And': ' e ',
  'settings.model.claudeStep3Suffix': ' su un whisper.cpp locale; altrimenti scrivi nella Dive Bar.',
};
