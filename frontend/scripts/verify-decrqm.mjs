import { spawn } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs/promises';
import http from 'node:http';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const DIST_DIR = path.resolve(__dirname, '..', 'dist');
const TIMEOUT_MS = 15000;
const WS_GUID = '258EAFA5-E914-47DA-95CA-C5AB0DC85B11';

const DECRQM_FRAME = Buffer.from('\x1b[?2026$p\x1b[?2027$p', 'utf8');
const MARKER_TEXT = 'DECRQM_RENDER_OK';
const MARKER_FRAME = Buffer.from(`${MARKER_TEXT}\r\n`, 'utf8');
const CPR_QUERY_FRAME = Buffer.from('\x1b[6n', 'utf8');

const MIME_TYPES = {
  '.html': 'text/html; charset=utf-8',
  '.js': 'application/javascript; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.woff2': 'font/woff2',
  '.txt': 'text/plain; charset=utf-8',
};

function encodeWsFrame(opcode, payload) {
  const buf = Buffer.isBuffer(payload) ? payload : Buffer.from(payload);
  let header;
  if (buf.length < 126) {
    header = Buffer.from([0x80 | opcode, buf.length]);
  } else if (buf.length < 65536) {
    header = Buffer.alloc(4);
    header[0] = 0x80 | opcode;
    header[1] = 126;
    header.writeUInt16BE(buf.length, 2);
  } else {
    throw new Error(`payload too large: ${buf.length}`);
  }
  return Buffer.concat([header, buf]);
}

function parseWsFrames(state, chunk, onFrame) {
  state.buf = Buffer.concat([state.buf, chunk]);
  while (state.buf.length >= 2) {
    const first = state.buf[0];
    const second = state.buf[1];
    const opcode = first & 0x0f;
    const masked = (second & 0x80) !== 0;
    let payloadLen = second & 0x7f;
    let offset = 2;

    if (payloadLen === 126) {
      if (state.buf.length < 4) return;
      payloadLen = state.buf.readUInt16BE(2);
      offset = 4;
    } else if (payloadLen === 127) {
      if (state.buf.length < 10) return;
      payloadLen = Number(state.buf.readBigUInt64BE(2));
      offset = 10;
    }

    const maskLen = masked ? 4 : 0;
    if (state.buf.length < offset + maskLen + payloadLen) return;

    const maskKey = masked ? state.buf.subarray(offset, offset + 4) : null;
    const data = Buffer.from(state.buf.subarray(offset + maskLen, offset + maskLen + payloadLen));
    if (maskKey) {
      for (let i = 0; i < data.length; i += 1) {
        data[i] ^= maskKey[i % 4];
      }
    }
    state.buf = state.buf.subarray(offset + maskLen + payloadLen);
    onFrame(opcode, data);
  }
}

function startTestServer() {
  const receivedBinary = [];
  const receivedText = [];
  let wsConnected = false;

  const server = http.createServer(async (req, res) => {
    const reqUrl = new URL(req.url || '/', 'http://127.0.0.1');
    let relPath = reqUrl.pathname === '/dist/' || reqUrl.pathname === '/dist'
      ? 'index.html'
      : reqUrl.pathname.replace(/^\/dist\//, '');
    const fullPath = path.resolve(DIST_DIR, relPath);
    if (fullPath !== DIST_DIR && !fullPath.startsWith(DIST_DIR + path.sep)) {
      res.writeHead(403);
      res.end('Forbidden');
      return;
    }
    try {
      const content = await fs.readFile(fullPath);
      const ext = path.extname(fullPath);
      res.writeHead(200, { 'Content-Type': MIME_TYPES[ext] || 'application/octet-stream' });
      res.end(content);
    } catch {
      res.writeHead(404);
      res.end('Not Found');
    }
  });

  server.on('upgrade', (req, socket) => {
    const key = req.headers['sec-websocket-key'];
    if (req.url !== '/ws' || typeof key !== 'string') {
      socket.destroy();
      return;
    }
    const accept = crypto.createHash('sha1').update(key + WS_GUID).digest('base64');
    socket.write(
      'HTTP/1.1 101 Switching Protocols\r\n' +
      'Upgrade: websocket\r\n' +
      'Connection: Upgrade\r\n' +
      `Sec-WebSocket-Accept: ${accept}\r\n\r\n`
    );
    wsConnected = true;

    const frameState = { buf: Buffer.alloc(0) };
    socket.on('data', (chunk) => {
      parseWsFrames(frameState, chunk, (opcode, data) => {
        if (opcode === 0x02) {
          receivedBinary.push(data.toString('utf8'));
        } else if (opcode === 0x01) {
          receivedText.push(data.toString('utf8'));
        } else if (opcode === 0x08) {
          socket.end();
        }
      });
    });

    // Send DECRQM queries first (matching Bubble Tea v2 / ultraviolet startup),
    // then visible content + DSR CPR (\x1b[6n) to prove WriteBuffer continues parsing subsequent frames.
    socket.write(encodeWsFrame(0x02, DECRQM_FRAME));
    socket.write(encodeWsFrame(0x02, MARKER_FRAME));
    socket.write(encodeWsFrame(0x02, CPR_QUERY_FRAME));
  });

  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(0, '127.0.0.1', () => {
      const addr = server.address();
      resolve({
        server,
        port: addr.port,
        getState: () => ({
          wsConnected,
          binaryJoined: receivedBinary.join(''),
          textMessages: receivedText,
        }),
      });
    });
  });
}

async function launchChrome() {
  const candidates = [
    process.env.CHROME_BIN,
    'google-chrome',
    'chromium',
    'chromium-browser',
  ].filter(Boolean);

  let lastErr;
  for (const bin of candidates) {
    try {
      const child = spawn(
        bin,
        [
          '--headless=new',
          '--no-sandbox',
          '--disable-gpu',
          '--disable-dev-shm-usage',
          '--remote-debugging-port=0',
          'about:blank',
        ],
        { stdio: ['ignore', 'ignore', 'pipe'] }
      );

      const wsEndpoint = await new Promise((resolve, reject) => {
        let stderrBuf = '';
        const timer = setTimeout(() => {
          reject(new Error(`timed out waiting for ${bin} DevTools endpoint`));
        }, TIMEOUT_MS);

        child.once('error', (err) => {
          clearTimeout(timer);
          reject(err);
        });
        child.once('exit', (code) => {
          clearTimeout(timer);
          reject(new Error(`${bin} exited early with code ${code}: ${stderrBuf}`));
        });
        child.stderr.on('data', (chunk) => {
          stderrBuf += chunk.toString('utf8');
          const m = stderrBuf.match(/DevTools listening on (ws:\/\/[^\s]+)/);
          if (m) {
            clearTimeout(timer);
            resolve(m[1]);
          }
        });
      });

      return { child, wsEndpoint };
    } catch (err) {
      lastErr = err;
    }
  }
  throw lastErr || new Error('no Chrome/Chromium binary found (set CHROME_BIN)');
}

async function connectPageCDP(browserWsUrl) {
  const httpBase = browserWsUrl.replace(/^ws:/, 'http:').replace(/\/devtools\/browser\/.*$/, '');
  const resp = await fetch(`${httpBase}/json/list`);
  const targets = await resp.json();
  const pageTarget = targets.find((t) => t.type === 'page' && t.webSocketDebuggerUrl);
  if (!pageTarget) {
    throw new Error('no debuggable Chrome page target found');
  }

  const ws = new WebSocket(pageTarget.webSocketDebuggerUrl);
  await new Promise((resolve, reject) => {
    ws.addEventListener('open', resolve, { once: true });
    ws.addEventListener('error', reject, { once: true });
  });

  let nextId = 1;
  const pending = new Map();
  const listeners = new Map();

  ws.addEventListener('message', (event) => {
    const msg = JSON.parse(String(event.data));
    if (msg.id && pending.has(msg.id)) {
      const { resolve, reject } = pending.get(msg.id);
      pending.delete(msg.id);
      if (msg.error) reject(new Error(msg.error.message));
      else resolve(msg.result);
    } else if (msg.method && listeners.has(msg.method)) {
      for (const fn of listeners.get(msg.method)) fn(msg.params);
    }
  });

  const send = (method, params = {}) => new Promise((resolve, reject) => {
    const id = nextId++;
    pending.set(id, { resolve, reject });
    ws.send(JSON.stringify({ id, method, params }));
  });

  const on = (method, fn) => {
    if (!listeners.has(method)) listeners.set(method, []);
    listeners.get(method).push(fn);
  };

  return { ws, send, on };
}

async function main() {
  const { server, port, getState } = await startTestServer();
  let chrome;
  let cdp;

  try {
    chrome = await launchChrome();
    cdp = await connectPageCDP(chrome.wsEndpoint);

    const exceptions = [];
    const consoleErrors = [];
    cdp.on('Runtime.exceptionThrown', (params) => {
      const details = params.exceptionDetails;
      exceptions.push(details?.exception?.description || details?.text || JSON.stringify(details));
    });
    cdp.on('Runtime.consoleAPICalled', (params) => {
      if (params.type === 'error') {
        consoleErrors.push(params.args.map((a) => a.value ?? a.description ?? '').join(' '));
      }
    });

    await cdp.send('Page.enable');
    await cdp.send('Runtime.enable');
    await cdp.send('Page.navigate', { url: `http://127.0.0.1:${port}/dist/` });

    const deadline = Date.now() + TIMEOUT_MS;
    const decrpm2026Re = /\x1b\[\?2026;[0-4]\$y/;
    const decrpm2027Re = /\x1b\[\?2027;[0-4]\$y/;
    const cprRow2Re = /\x1b\[2;1R/;
    let xtermMounted = false;

    while (Date.now() < deadline) {
      if (exceptions.length > 0) break;

      const evalRes = await cdp.send('Runtime.evaluate', {
        expression: `Boolean(document.querySelector('.xterm-screen'))`,
        returnByValue: true,
      });
      xtermMounted = Boolean(evalRes?.result?.value);

      const st = getState();
      if (
        xtermMounted &&
        decrpm2026Re.test(st.binaryJoined) &&
        decrpm2027Re.test(st.binaryJoined) &&
        cprRow2Re.test(st.binaryJoined)
      ) {
        break;
      }
      await new Promise((r) => setTimeout(r, 100));
    }

    const finalState = getState();
    if (exceptions.length > 0) {
      throw new Error(`Uncaught browser exception(s):\n${exceptions.join('\n')}`);
    }
    if (consoleErrors.length > 0) {
      throw new Error(`Browser console.error(s):\n${consoleErrors.join('\n')}`);
    }
    if (!finalState.wsConnected) {
      throw new Error('Browser never connected to /ws');
    }
    if (!xtermMounted) {
      throw new Error('xterm.js screen never mounted in DOM');
    }
    if (!decrpm2026Re.test(finalState.binaryJoined)) {
      throw new Error(`Missing DECRPM reply for mode 2026; received: ${JSON.stringify(finalState.binaryJoined)}`);
    }
    if (!decrpm2027Re.test(finalState.binaryJoined)) {
      throw new Error(`Missing DECRPM reply for mode 2027; received: ${JSON.stringify(finalState.binaryJoined)}`);
    }
    if (!cprRow2Re.test(finalState.binaryJoined)) {
      throw new Error(`Missing post-DECRQM CPR reply \\x1b[2;1R (WriteBuffer may have stalled); received: ${JSON.stringify(finalState.binaryJoined)}`);
    }

    console.log(
      `PASS: DECRQM 2026/2027 & post-DECRQM CPR replied cleanly (${JSON.stringify(finalState.binaryJoined)}), ` +
      `resize events=${finalState.textMessages.length}, 0 browser errors.`
    );
  } finally {
    if (cdp?.ws && cdp.ws.readyState === WebSocket.OPEN) {
      cdp.ws.close();
    }
    if (chrome?.child) {
      chrome.child.kill('SIGTERM');
    }
    server.close();
  }
}

main().catch((err) => {
  console.error(`FAIL: ${err.stack || err.message}`);
  process.exit(1);
});
