import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;

// Port of desktop/src/main/secrets.ts. The API keys (realtime provider and
// MiniMax planner) are encrypted with the OS (DPAPI on Windows) and stored in
// secrets.json. A plaintext key is never written to disk, shown in the UI or
// logged; it only goes to the sidecar's private environment.

/// Encrypts and decrypts with OS secure storage.
abstract interface class SecretCipher {
  Future<Uint8List> protect(Uint8List data);
  Future<Uint8List> unprotect(Uint8List data);
}

/// DPAPI through the Windows runner (windows/runner/dive_shell.cpp), bound to
/// the current Windows user.
class MethodChannelCipher implements SecretCipher {
  const MethodChannelCipher([this._channel = const MethodChannel('dive/shell')]);

  final MethodChannel _channel;

  Future<Uint8List> _run(String method, Uint8List data) async {
    try {
      final result = await _channel.invokeMethod<Uint8List>(method, {'data': data});
      if (result == null) {
        throw const SecretStoreException('OS secure storage is not available on this system');
      }
      return result;
    } on PlatformException {
      throw const SecretStoreException('OS secure storage is not available on this system');
    } on MissingPluginException {
      throw const SecretStoreException('OS secure storage is not available on this system');
    }
  }

  @override
  Future<Uint8List> protect(Uint8List data) => _run('secret.protect', data);

  @override
  Future<Uint8List> unprotect(Uint8List data) => _run('secret.unprotect', data);
}

class SecretStoreException implements Exception {
  const SecretStoreException(this.message);

  final String message;

  @override
  String toString() => message;
}

class SecretStore {
  SecretStore(this.filePath, this._cipher);

  static const maxKeyLength = 8192;

  final String filePath;
  final SecretCipher _cipher;

  static const _live = 'liveApiKey';
  static const _planner = 'plannerApiKey';

  bool hasLiveApiKey() => _entry(_live) != null;
  Future<String?> getLiveApiKey() => _get(_live);
  Future<void> setLiveApiKey(String key) => _set(_live, key);
  Future<void> clearLiveApiKey() => _clear(_live);

  bool hasPlannerApiKey() => _entry(_planner) != null;
  Future<String?> getPlannerApiKey() => _get(_planner);
  Future<void> setPlannerApiKey(String key) => _set(_planner, key);
  Future<void> clearPlannerApiKey() => _clear(_planner);

  /// The stored key, or null when there is none or it cannot be decrypted
  /// (for example after the profile was copied to another Windows user).
  Future<String?> _get(String kind) async {
    final encrypted = _entry(kind)?['encrypted'];
    if (encrypted == null) {
      return null;
    }
    try {
      final plain = await _cipher.unprotect(base64Decode(encrypted));
      final value = utf8.decode(plain).trim();
      return value.isEmpty ? null : value;
    } on Object {
      return null;
    }
  }

  Future<void> _set(String kind, String key) async {
    final trimmed = key.trim();
    if (trimmed.isEmpty) {
      throw const SecretStoreException('API key must not be empty');
    }
    if (trimmed.length > maxKeyLength) {
      throw const SecretStoreException('API key is too long');
    }
    final encrypted = await _cipher.protect(Uint8List.fromList(utf8.encode(trimmed)));
    await _write({
      ..._read(),
      kind: {
        'encrypted': base64Encode(encrypted),
        'updatedAt': DateTime.now().toUtc().toIso8601String(),
      },
    });
  }

  Future<void> _clear(String kind) => _write(_read()..remove(kind));

  Map<String, String>? _entry(String kind) => _read()[kind];

  /// The readable entries of secrets.json.
  Map<String, Map<String, String>> _read() {
    Object? raw;
    try {
      raw = jsonDecode(File(filePath).readAsStringSync());
    } on Object {
      return {};
    }
    return {
      if (raw is Map)
        for (final kind in const [_live, _planner])
          if (raw[kind] case {'encrypted': final String encrypted} when encrypted.isNotEmpty)
            kind: {
              'encrypted': encrypted,
              'updatedAt': switch (raw[kind]) {
                {'updatedAt': final String at} => at,
                _ => '',
              },
            },
    };
  }

  Future<void> _write(Map<String, Map<String, String>> entries) async {
    final data = {'version': 1, ...entries};
    await Directory(p.dirname(filePath)).create(recursive: true);
    final temp = File('$filePath.tmp');
    await temp.writeAsString('${const JsonEncoder.withIndent('  ').convert(data)}\n');
    await temp.rename(filePath);
  }
}
