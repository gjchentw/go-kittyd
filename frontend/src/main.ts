import '@xterm/xterm/css/xterm.css';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { Unicode11Addon } from '@xterm/addon-unicode11';
import { WebglAddon } from '@xterm/addon-webgl';

const FONT_FAMILY = "'Sarasa Fixed TC', monospace";
const FONT_SIZE = 16;
const FONT_LOAD_TIMEOUT_MS = 1500;

async function waitForFonts(timeoutMs: number): Promise<void> {
  if (!('fonts' in document)) {
    return;
  }

  const loadPromise = Promise.allSettled([
    document.fonts.load(`400 ${FONT_SIZE}px "Sarasa Fixed TC"`),
    document.fonts.load(`700 ${FONT_SIZE}px "Sarasa Fixed TC"`),
    document.fonts.ready,
  ]);

  await Promise.race([
    loadPromise,
    new Promise<void>((resolve) => {
      window.setTimeout(resolve, timeoutMs);
    }),
  ]);
}

function attachWebglWithFallback(term: Terminal): void {
  try {
    const webglAddon = new WebglAddon();
    webglAddon.onContextLoss(() => {
      webglAddon.dispose();
    });
    term.loadAddon(webglAddon);
  } catch {
    // Gracefully fall back to xterm.js default DOM renderer.
  }
}

async function startTerminal(): Promise<void> {
  const elem = document.getElementById('terminal');
  if (!elem) {
    return;
  }

  await waitForFonts(FONT_LOAD_TIMEOUT_MS);

  const term = new Terminal({
    fontFamily: FONT_FAMILY,
    fontSize: FONT_SIZE,
    lineHeight: 1.0,
    customGlyphs: true,
    rescaleOverlappingGlyphs: true,
    allowProposedApi: true,
    theme: {
      background: '#1a1b26',
      foreground: '#a9b1d6',
    },
  });

  const fitAddon = new FitAddon();
  term.loadAddon(fitAddon);

  const unicode11Addon = new Unicode11Addon();
  term.loadAddon(unicode11Addon);
  term.unicode.activeVersion = '11';

  term.open(elem);
  attachWebglWithFallback(term);
  fitAddon.fit();
  term.focus();

  if ('fonts' in document) {
    document.fonts.addEventListener('loadingdone', () => {
      term.clearTextureAtlas();
    });
  }

  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const wsUrl = `${protocol}//${window.location.host}/ws`;
  const socket = new WebSocket(wsUrl);
  socket.binaryType = 'arraybuffer';

  const encoder = new TextEncoder();

  const sendResize = (rows: number, cols: number): void => {
    if (socket.readyState === WebSocket.OPEN && rows > 0 && cols > 0) {
      socket.send(
        JSON.stringify({
          type: 'resize',
          rows,
          cols,
        })
      );
    }
  };

  let resizeFrame = 0;
  const scheduleFit = (): void => {
    if (resizeFrame !== 0) {
      return;
    }
    resizeFrame = window.requestAnimationFrame(() => {
      resizeFrame = 0;
      fitAddon.fit();
    });
  };

  socket.onopen = () => {
    fitAddon.fit();
    sendResize(term.rows, term.cols);
  };

  socket.onmessage = (event: MessageEvent) => {
    if (event.data instanceof ArrayBuffer) {
      term.write(new Uint8Array(event.data));
    } else if (typeof event.data === 'string') {
      term.write(event.data);
    }
  };

  socket.onclose = () => {
    term.write('\r\nConnection closed.\r\n');
  };

  term.onData((data: string) => {
    if (socket.readyState === WebSocket.OPEN) {
      socket.send(encoder.encode(data));
    }
  });

  term.onResize(({ rows, cols }) => {
    sendResize(rows, cols);
  });

  const resizeObserver = new ResizeObserver(() => {
    scheduleFit();
  });
  resizeObserver.observe(elem);
  window.addEventListener('resize', scheduleFit);
}

void startTerminal();
