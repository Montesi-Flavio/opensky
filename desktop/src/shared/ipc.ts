export const IPC = {
  PING: 'dive:ping',
  CONFIG_GET: 'dive:config-get',
  TASK_SUBMIT: 'dive:task-submit',
  STOP: 'dive:stop',
  CONFIRM: 'dive:confirm',
  FRAME_DATA_URL: 'dive:frame-data-url',
  EVENT: 'dive:event',
  STATUS: 'dive:status',
  STATUS_GET: 'dive:status-get',
} as const;
