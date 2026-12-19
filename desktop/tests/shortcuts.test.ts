import test from 'node:test';
import assert from 'node:assert/strict';
import {
  isListeningToggleKey,
  listeningToggleLabel,
} from '../src/shared/shortcuts';

test('listening toggle shortcut matches Ctrl/Cmd+Shift+Space only', () => {
  assert.equal(
    isListeningToggleKey({ key: ' ', code: 'Space', ctrlKey: true, shiftKey: true }),
    true,
  );
  assert.equal(
    isListeningToggleKey({ key: ' ', code: 'Space', metaKey: true, shiftKey: true }),
    true,
  );
  assert.equal(
    isListeningToggleKey({ key: ' ', ctrlKey: true, shiftKey: true, altKey: true }),
    false,
  );
  assert.equal(
    isListeningToggleKey({ key: ' ', ctrlKey: true }),
    false,
  );
  assert.equal(
    isListeningToggleKey({ key: ' ', shiftKey: true }),
    false,
  );
  assert.equal(
    isListeningToggleKey({ key: 'a', code: 'KeyA', ctrlKey: true, shiftKey: true }),
    false,
  );
});

test('listening toggle label is platform aware', () => {
  assert.equal(listeningToggleLabel('darwin'), '⌘⇧Space');
  assert.equal(listeningToggleLabel('win32'), 'Ctrl+Shift+Space');
  assert.equal(listeningToggleLabel('linux'), 'Ctrl+Shift+Space');
});
