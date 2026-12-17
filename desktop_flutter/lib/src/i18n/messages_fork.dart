// Messages for features only this fork has (the experimental Claude provider).
// They are not in the Electron catalogs, so tool/gen_i18n.mjs does not touch
// this file; i18n.dart merges it over the generated catalogs. Keys that also
// exist upstream (e.g. settings.mockNoCreds) override the upstream text.

const Map<String, String> forkMessagesEn = {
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
