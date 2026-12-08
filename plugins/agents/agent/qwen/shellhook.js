'use strict';

const SEPARATORS = ' \t\n;&|<>()';

const BACKGROUND = 'Refused: this session does not run commands in the background (is_background). ' +
  'Send the command again without is_background and wait for its result. ' +
  'For a long test, give it a time limit, for example `go test -timeout 40m ./x`.';

const AMPERSAND = 'Refused: `&` runs a command in the background, and this session does not do that. ' +
  'Remove the `&` and run the command in the foreground. To join commands, send each command in its own shell call.';

const PLACES = {
  '&&': 'joins commands with `&&`',
  '||': 'joins commands with `||`',
  ';': 'joins commands with `;`',
  newline: 'puts commands on separate lines',
};

function chain(op) {
  return `Refused: run one command in each shell call. This command ${PLACES[op]}. ` +
    'Send each command in its own shell call. To run a command in a folder, set the `directory` parameter of the shell call, ' +
    'or use a form that needs no `cd`: `go test ./x`, `git -C x status`. ' +
    'A pipe (`|`) is allowed, for example `git diff | tail`. ' +
    'Text in quotes or in a heredoc (`git commit -F - <<\'EOF\'`) is not read as commands.';
}

function firstOperator(cmd) {
  let i = 0;
  const pending = [];

  function skipHeredocs() {
    for (const h of pending) {
      while (i < cmd.length) {
        let end = cmd.indexOf('\n', i);
        if (end < 0) end = cmd.length;
        let line = cmd.slice(i, end);
        i = end + 1;
        if (h.strip) line = line.replace(/^\t+/, '');
        if (line === h.word) break;
      }
    }
    pending.length = 0;
  }

  function readWord() {
    let word = '';
    while (i < cmd.length && !SEPARATORS.includes(cmd[i])) {
      const c = cmd[i];
      if (c === "'" || c === '"') {
        const end = cmd.indexOf(c, i + 1);
        const stop = end < 0 ? cmd.length : end;
        word += cmd.slice(i + 1, stop);
        i = stop + 1;
      } else if (c === '\\') {
        word += cmd[i + 1] ?? '';
        i += 2;
      } else {
        word += c;
        i++;
      }
    }
    return word;
  }

  function ansiQuoted() {
    while (i < cmd.length) {
      if (cmd[i] === '\\') {
        i += 2;
        continue;
      }
      i++;
      if (cmd[i - 1] === "'") return;
    }
  }

  function doubleQuoted() {
    while (i < cmd.length) {
      const c = cmd[i];
      if (c === '\\') {
        i += 2;
        continue;
      }
      if (c === '"') {
        i++;
        return null;
      }
      if (c === '$' && cmd[i + 1] === '(') {
        i += 2;
        const op = scan(true);
        if (op) return op;
        continue;
      }
      i++;
    }
    return null;
  }

  function scan(inner) {
    let wordStart = true;
    let depth = 0;
    while (i < cmd.length) {
      const c = cmd[i];
      const next = cmd[i + 1];
      if (c === '\\') {
        i += 2;
        wordStart = false;
        continue;
      }
      if (c === "'") {
        const end = cmd.indexOf("'", i + 1);
        i = end < 0 ? cmd.length : end + 1;
        wordStart = false;
        continue;
      }
      if (c === '$' && next === "'") {
        i += 2;
        ansiQuoted();
        wordStart = false;
        continue;
      }
      if (c === '"') {
        i++;
        const op = doubleQuoted();
        if (op) return op;
        wordStart = false;
        continue;
      }
      if (c === '$' && next === '(') {
        i += 2;
        const op = scan(true);
        if (op) return op;
        wordStart = false;
        continue;
      }
      if (c === '#' && wordStart) {
        while (i < cmd.length && cmd[i] !== '\n') i++;
        continue;
      }
      if (c === '\n') {
        i++;
        wordStart = true;
        if (pending.length) {
          skipHeredocs();
          continue;
        }
        if (!inner && cmd.slice(i).trim() !== '') return 'newline';
        continue;
      }
      if (c === '<' && next === '<') {
        if (cmd[i + 2] === '<') {
          i += 3;
          wordStart = true;
          continue;
        }
        i += 2;
        const strip = cmd[i] === '-';
        if (strip) i++;
        while (cmd[i] === ' ' || cmd[i] === '\t') i++;
        pending.push({ word: readWord(), strip });
        wordStart = false;
        continue;
      }
      if (inner && c === '(') depth++;
      if (inner && c === ')') {
        if (depth === 0) {
          i++;
          return null;
        }
        depth--;
      }
      if (c === '&') {
        if (next === '&') return '&&';
        const prev = cmd[i - 1];
        if (prev !== '>' && prev !== '<' && prev !== '|' && next !== '>') return '&';
      }
      if (c === '|' && next === '|') return '||';
      if (c === ';' && cmd.slice(i + 1).trim() !== '') return ';';
      wordStart = SEPARATORS.includes(c);
      i++;
    }
    return null;
  }

  return scan(false);
}

function refusal(input) {
  if (input.is_background === true) return BACKGROUND;
  const op = firstOperator(String(input.command ?? ''));
  if (op === '&') return AMPERSAND;
  return op ? chain(op) : '';
}

let raw = '';
process.stdin.setEncoding('utf8');
process.stdin.on('data', (chunk) => {
  raw += chunk;
});
process.stdin.on('end', () => {
  let event;
  try {
    event = JSON.parse(raw);
  } catch {
    return;
  }
  const reason = refusal(event.tool_input ?? {});
  if (!reason) return;
  process.stdout.write(JSON.stringify({
    hookSpecificOutput: { hookEventName: 'PreToolUse', permissionDecision: 'deny', permissionDecisionReason: reason },
  }));
});
