import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:path/path.dart' as p;

// Port of desktop/src/main/secrets.ts. The realtime provider API key is
// encrypted with the OS (DPAPI on Windows) and stored in secrets.json. The plaintext key is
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

  bool hasLiveApiKey() => _readEncrypted() != null;

  /// The stored key, or null when there is none or it cannot be decrypted
  /// (for example after the profile was copied to another Windows user).
  Future<String?> getLiveApiKey() async {
    final encrypted = _readEncrypted();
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

  Future<void> setLiveApiKey(String key) async {
    final trimmed = key.trim();
    if (trimmed.isEmpty) {
      throw const SecretStoreException('API key must not be empty');
    }
    if (trimmed.length > maxKeyLength) {
      throw const SecretStoreException('API key is too long');
    }
    final encrypted = await _cipher.protect(Uint8List.fromList(utf8.encode(trimmed)));
    await _write({
      'version': 1,
      'liveApiKey': {
        'encrypted': base64Encode(encrypted),
        'updatedAt': DateTime.now().toUtc().toIso8601String(),
      },
    });
  }

  Future<void> clearLiveApiKey() => _write({'version': 1});

  String? _readEncrypted() {
    try {
      final raw = jsonDecode(File(filePath).readAsStringSync());
      final key = raw is Map ? raw['liveApiKey'] : null;
      final encrypted = key is Map ? key['encrypted'] : null;
      return encrypted is String && encrypted.isNotEmpty ? encrypted : null;
    } on Object {
      return null;
    }
  }

  Future<void> _write(Map<String, Object> data) async {
    await Directory(p.dirname(filePath)).create(recursive: true);
    final temp = File('$filePath.tmp');
    await temp.writeAsString('${const JsonEncoder.withIndent('  ').convert(data)}\n');
    await temp.rename(filePath);
  }
}
