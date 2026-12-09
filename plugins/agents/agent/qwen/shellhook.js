'use strict';

const fs = require('node:fs');
const path = require('node:path');

const GIT = new Set(['status', 'diff', 'log', 'show', 'add', 'commit', 'blame']);
const FILTERS = new Set(['head', 'tail', 'wc', 'grep', 'rg', 'sort', 'uniq', 'cat']);
const RUNS_CODE = new Map([['rg', /^--(pre|pre-glob|hostname-bin)(=|$)/], ['sort', /^--co/]]);
const ENV_PREFIX = /^\s*(\/usr\/bin\/)?env[ \t]+[^ \t|&;<>\n]/;

const ENV = 'Refused: do not put `env` before a command. Write the variables first, with no `env`: ' +
  '`CLUBMATE_AGENT_SESSION= CLUBMATE_WORKSPACE_ID= go test ./x`. `VAR=` gives a variable an empty value.';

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
  const command = String(input.command ?? '');
  const op = firstOperator(command);
  if (op === '&') return AMPERSAND;
  if (op) return chain(op);
  return ENV_PREFIX.test(command) ? ENV : '';
}

function pipeline(cmd) {
  const parts = [[]];
  let word = null;
  let i = 0;
  const add = (text, length) => {
    word = (word ?? '') + text;
    i += length;
  };
  const end = () => {
    if (word !== null) parts[parts.length - 1].push(word);
    word = null;
  };
  const variable = () => {
    const found = /^\$(CLUBMATE_TEST_DIR(?!\w)|\{CLUBMATE_TEST_DIR\})/.exec(cmd.slice(i));
    const value = process.env.CLUBMATE_TEST_DIR;
    if (!found || !value) return false;
    add(value, found[0].length);
    return true;
  };
  const doubleQuoted = () => {
    add('', 1);
    while (i < cmd.length && cmd[i] !== '"') {
      if (cmd[i] === '`') return false;
      if (cmd[i] === '$') {
        if (!variable()) return false;
      } else if (cmd[i] === '\\' && '$`"\\\n'.includes(cmd[i + 1])) {
        add(cmd[i + 1] === '\n' ? '' : cmd[i + 1], 2);
      } else {
        add(cmd[i], 1);
      }
    }
    i++;
    return i <= cmd.length;
  };

  while (i < cmd.length) {
    const c = cmd[i];
    const quiet = word === null && /^(2>&1|2?>\/dev\/null)(?=$|[ \t|])/.exec(cmd.slice(i));
    if (quiet) {
      i += quiet[0].length;
    } else if (c === ' ' || c === '\t') {
      end();
      i++;
    } else if (c === '|') {
      end();
      parts.push([]);
      i++;
    } else if (c === "'") {
      const stop = cmd.indexOf("'", i + 1);
      if (stop < 0) return null;
      add(cmd.slice(i + 1, stop), stop + 1 - i);
    } else if (c === '"') {
      if (!doubleQuoted()) return null;
    } else if (c === '$') {
      if (!variable()) return null;
    } else if (c === '\\') {
      if (cmd[i + 1] === '\n') i += 2;
      else add(cmd[i + 1] ?? '', 2);
    } else if (';&<>()`{}*?[]\n\r'.includes(c) || (word === null && (c === '~' || c === '#'))) {
      return null;
    } else {
      add(c, 1);
    }
  }
  end();
  return parts.every((part) => part.length) ? parts : null;
}

function real(file) {
  try {
    return fs.realpathSync.native(file);
  } catch {
    return '';
  }
}

function from(cwd, file) {
  return path.isAbsolute(file) ? file : `${cwd}/${file}`;
}

function inside(root, file) {
  return root !== '' && file.startsWith(root + path.sep);
}

function ownGit([name, flag, dir, subcommand], cwd, worktree) {
  if (name !== 'git' || flag !== '-C' || !GIT.has(subcommand)) return false;
  const target = real(from(cwd, dir));
  if (target !== worktree && !inside(worktree, target)) return false;
  for (let d = target; d !== worktree; d = path.dirname(d)) {
    if (fs.existsSync(path.join(d, '.git'))) return false;
  }
  return true;
}

function ownRm([name, ...args], cwd, roots) {
  if (name !== 'rm') return false;
  let first = 0;
  while (/^-[fv]+$/.test(args[first] ?? '')) first++;
  if (args[first] === '--') first++;
  const files = args.slice(first);
  return files.length > 0 && files.every((file) => {
    const dir = real(from(cwd, path.dirname(file)));
    const base = path.basename(file);
    if (file.startsWith('-') || !dir || base === '.' || base === '..') return false;
    const target = path.join(dir, base);
    return roots.some((root) => inside(root, target) && !target.slice(root.length).toLowerCase().split(path.sep).includes('.git'));
  });
}

function filter([name, ...args]) {
  return FILTERS.has(name) && !args.some((arg) => RUNS_CODE.get(name)?.test(arg));
}

function allowed(input) {
  const worktree = real(process.env.CLUBMATE_QWEN_WORKTREE ?? '');
  const parts = pipeline(String(input.command ?? '').trim());
  if (!worktree || !parts) return false;
  const [first, ...rest] = parts;
  if (!rest.every(filter)) return false;
  const cwd = input.directory || worktree;
  return ownGit(first, cwd, worktree) || ownRm(first, cwd, [worktree, real(process.env.CLUBMATE_TEST_DIR ?? '')]);
}

function answer(event) {
  const input = event.tool_input ?? {};
  if (event.hook_event_name === 'PermissionRequest') {
    return allowed(input) ? { hookEventName: 'PermissionRequest', decision: { behavior: 'allow' } } : null;
  }
  const reason = refusal(input);
  return reason ? { hookEventName: 'PreToolUse', permissionDecision: 'deny', permissionDecisionReason: reason } : null;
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
  const output = answer(event);
  if (output) process.stdout.write(JSON.stringify({ hookSpecificOutput: output }));
});
