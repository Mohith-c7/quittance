/** The key that is held down for a command on this kind of machine. */
export const commandKey = /Mac|iPhone|iPad/.test(navigator.userAgent) ? "Cmd" : "Ctrl";
