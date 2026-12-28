import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;

import 'settings.dart';

// Port of desktop/src/main/secrets.ts. The API keys ([ApiKeyKind]) are encrypted
// with the OS (DPAPI on Windows) and stored in secrets.json. A plaintext key is
// never written to disk, shown in the UI or logged; it only goes to the
// sidecar's private environment.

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

  /// The kinds with a stored key.
  Set<ApiKeyKind> get stored => _read().keys.toSet();

  /// The stored key, or null when there is none or it cannot be decrypted
  /// (for example after the profile was copied to another Windows user).
  Future<String?> get(ApiKeyKind kind) async {
    final encrypted = _read()[kind]?['encrypted'];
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

  Future<void> set(ApiKeyKind kind, String key) async {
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

  Future<void> clear(ApiKeyKind kind) => _write(_read()..remove(kind));

  /// The readable entries of secrets.json.
  Map<ApiKeyKind, Map<String, String>> _read() {
    Object? raw;
    try {
      raw = jsonDecode(File(filePath).readAsStringSync());
    } on Object {
      return {};
    }
    return {
      if (raw is Map)
        for (final kind in ApiKeyKind.values)
          if (raw[kind.entry] case {'encrypted': final String encrypted} when encrypted.isNotEmpty)
            kind: {
              'encrypted': encrypted,
              'updatedAt': switch (raw[kind.entry]) {
                {'updatedAt': final String at} => at,
                _ => '',
              },
            },
    };
  }

  Future<void> _write(Map<ApiKeyKind, Map<String, String>> entries) async {
    final data = {'version': 1, for (final entry in entries.entries) entry.key.entry: entry.value};
    await Directory(p.dirname(filePath)).create(recursive: true);
    final temp = File('$filePath.tmp');
    await temp.writeAsString('${const JsonEncoder.withIndent('  ').convert(data)}\n');
    await temp.rename(filePath);
  }
}
