import './hud.css';
import type { HudState } from '../shared/rpc';

const card = document.getElementById('hud')!;
const titleEl = document.getElementById('hud-title')!;
const badgeEl = document.getElementById('hud-badge')!;
const detailEl = document.getElementById('hud-detail')!;
const subEl = document.getElementById('hud-sub')!;

function render(state: HudState): void {
  card.className = 'hud-card';
  let title = 'iCode Dive';
  let badge = 'Ready';
  let detail = '';
  let sub = 'Hold Ctrl+Shift+Space to talk';
  let visual = 'idle';

  if (state.approvalPending > 0) {
    visual = 'review';
    title = state.approvalName ? `Review required: ${state.approvalName}` : 'Review required';
    badge = 'Approval';
    detail = 'Approve or deny in the iCode Dive window';
    sub = 'Your action is needed before the task continues';
  } else if (state.voiceState === 'listening') {
    visual = 'listening';
    title = 'Listening…';
    badge = 'Listening';
    detail = 'Speak now, release to transcribe';
    sub = 'Release the shortcut when you are done';
  } else if (state.voiceState === 'processing') {
    visual = 'processing';
    title = 'Transcribing…';
    badge = 'Working';
    detail = state.transcript || 'Processing audio with local speech recognition';
    sub = 'Transcript will be submitted automatically';
  } else if (state.taskState === 'planning' || state.taskState === 'executing') {
    visual = 'working';
    title = state.taskState === 'executing' ? 'Working on your task' : 'Planning next step';
    badge = 'Running';
    detail = state.lastTool ? `Tool: ${state.lastTool}` : 'Waiting for the model';
    sub = 'Press Esc twice to stop';
  } else if (state.taskState === 'reviewing') {
    visual = 'review';
    title = 'Waiting for review';
    badge = 'Approval';
    detail = 'Approve or deny in the iCode Dive window';
    sub = 'Your action is needed before the task continues';
  } else if (state.taskState === 'error' || state.error || state.voiceError) {
    visual = 'error';
    title = 'Something went wrong';
    badge = 'Error';
    detail = state.voiceError || state.error || 'Task failed';
    sub = 'Check the iCode Dive window for details';
  } else if (state.taskState === 'done') {
    visual = 'done';
    title = 'Done';
    badge = 'Complete';
    detail = state.transcript || 'Task completed';
    sub = 'Press Esc twice to stop a running task';
  } else if (state.taskState === 'stopped') {
    visual = 'idle';
    title = 'Stopped';
    badge = 'Stopped';
    detail = state.transcript || 'Task stopped';
    sub = 'Hold Ctrl+Shift+Space to talk';
  } else if (!state.sidecarAlive) {
    visual = 'error';
    title = 'Sidecar offline';
    badge = 'Offline';
    detail = 'iCode Dive runtime is not connected';
    sub = 'Check the iCode Dive window';
  }

  card.classList.add(`state-${visual}`);
  titleEl.textContent = title;
  badgeEl.textContent = badge;
  detailEl.textContent = detail;
  subEl.textContent = sub;
}

window.hud?.onState(render);
