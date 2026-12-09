import '@xterm/xterm/css/xterm.css';
import { Terminal, type ITheme } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { Unicode11Addon } from '@xterm/addon-unicode11';
import { WebglAddon } from '@xterm/addon-webgl';
import {
  computeDownscaleFactor,
  computeFixedGridLayout,
  parseScaleQuery,
  type ScaleMode,
} from './layout.ts';

type CursorStyle = 'block' | 'underline' | 'bar';
type RendererMode = 'auto' | 'webgl' | 'dom';

interface ClientUIConfig {
  title: string;
  lang: string;
  cols: number;
  rows: number;
  scaleMode: ScaleMode;
  scaleRatio: number;
  fontSize: number;
  minFontSize: number;
  maxFontSize: number;
  fontFamily: string;
  lineHeight: number;
  theme: ITheme;
  cursorStyle: CursorStyle;
  cursorBlink?: boolean;
  wsPath: string;
  closeMessage: string;
  scrollback?: number;
  renderer: RendererMode;
}

const DEFAULT_CONFIG: ClientUIConfig = {
  title: 'Kittyd Terminal',
  lang: 'zh-Hant',
  cols: 0,
  rows: 0,
  scaleMode: 'fit',
  scaleRatio: 1.0,
  fontSize: 16,
  minFontSize: 10,
  maxFontSize: 0,
  fontFamily: "'Sarasa Fixed TC', monospace",
  lineHeight: 1.0,
  theme: {
    background: '#1a1b26',
    foreground: '#a9b1d6',
  },
  cursorStyle: 'block',
  wsPath: '/ws',
  closeMessage: '\r\nConnection closed.\r\n',
  renderer: 'auto',
};

const FONT_LOAD_TIMEOUT_MS = 1500;

function readClientConfig(): ClientUIConfig {
  const el = document.getElementById('kittyd-config');
  if (!el || !el.textContent) {
    return DEFAULT_CONFIG;
  }
  try {
    const raw = JSON.parse(el.textContent) as Partial<ClientUIConfig>;
    const cols = typeof raw.cols === 'number' && raw.cols > 0 ? Math.min(Math.round(raw.cols), 500) : 0;
    const rows = typeof raw.rows === 'number' && raw.rows > 0 ? Math.min(Math.round(raw.rows), 500) : 0;
    const fixedGrid = cols > 0 && rows > 0;
    let scaleMode: ScaleMode = fixedGrid ? 'maximize' : 'fit';
    if (fixedGrid && (raw.scaleMode === 'maximize' || raw.scaleMode === 'fixed')) {
      scaleMode = raw.scaleMode;
    }
    const wsPath =
      typeof raw.wsPath === 'string' && raw.wsPath.startsWith('/') && !raw.wsPath.includes('://')
        ? raw.wsPath
        : DEFAULT_CONFIG.wsPath;

    return {
      title: typeof raw.title === 'string' && raw.title.trim() ? raw.title : DEFAULT_CONFIG.title,
      lang: typeof raw.lang === 'string' && raw.lang.trim() ? raw.lang : DEFAULT_CONFIG.lang,
      cols: fixedGrid ? cols : 0,
      rows: fixedGrid ? rows : 0,
      scaleMode,
      scaleRatio: typeof raw.scaleRatio === 'number' && raw.scaleRatio > 0 ? raw.scaleRatio : 1.0,
      fontSize: typeof raw.fontSize === 'number' && raw.fontSize > 0 ? Math.round(raw.fontSize) : DEFAULT_CONFIG.fontSize,
      minFontSize:
        typeof raw.minFontSize === 'number' && raw.minFontSize > 0
          ? Math.round(raw.minFontSize)
          : DEFAULT_CONFIG.minFontSize,
      maxFontSize: typeof raw.maxFontSize === 'number' && raw.maxFontSize > 0 ? Math.round(raw.maxFontSize) : 0,
      fontFamily:
        typeof raw.fontFamily === 'string' && raw.fontFamily.trim() ? raw.fontFamily : DEFAULT_CONFIG.fontFamily,
      lineHeight: typeof raw.lineHeight === 'number' && raw.lineHeight > 0 ? raw.lineHeight : DEFAULT_CONFIG.lineHeight,
      theme: {
        ...DEFAULT_CONFIG.theme,
        ...(raw.theme && typeof raw.theme === 'object' ? raw.theme : {}),
      },
      cursorStyle:
        raw.cursorStyle === 'underline' || raw.cursorStyle === 'bar' ? raw.cursorStyle : DEFAULT_CONFIG.cursorStyle,
      cursorBlink: typeof raw.cursorBlink === 'boolean' ? raw.cursorBlink : undefined,
      wsPath,
      closeMessage: typeof raw.closeMessage === 'string' && raw.closeMessage !== '' ? raw.closeMessage : DEFAULT_CONFIG.closeMessage,
      scrollback: typeof raw.scrollback === 'number' && raw.scrollback >= 0 ? Math.round(raw.scrollback) : undefined,
      renderer: raw.renderer === 'webgl' || raw.renderer === 'dom' ? raw.renderer : DEFAULT_CONFIG.renderer,
    };
  } catch {
    return DEFAULT_CONFIG;
  }
}

async function waitForFonts(fontSize: number, timeoutMs: number): Promise<void> {
  if (!('fonts' in document)) {
    return;
  }

  const loadPromise = Promise.allSettled([
    document.fonts.load(`400 ${fontSize}px "Sarasa Fixed TC"`),
    document.fonts.load(`700 ${fontSize}px "Sarasa Fixed TC"`),
    document.fonts.ready,
  ]);

  await Promise.race([
    loadPromise,
    new Promise<void>((resolve) => {
      window.setTimeout(resolve, timeoutMs);
    }),
  ]);
}

function attachWebglWithFallback(term: Terminal, renderer: RendererMode): void {
  if (renderer === 'dom') {
    return;
  }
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

function getViewportSize(stage: HTMLElement): { width: number; height: number } {
  const vv = window.visualViewport;
  const stageW = stage.clientWidth || window.innerWidth;
  const stageH = stage.clientHeight || window.innerHeight;
  const width = vv ? Math.min(stageW, vv.width) : stageW;
  const height = vv ? Math.min(stageH, vv.height) : stageH;
  return { width: Math.max(1, width), height: Math.max(1, height) };
}

function measureScreenSize(termElem: HTMLElement): { width: number; height: number } {
  const screen = termElem.querySelector<HTMLElement>('.xterm-screen');
  if (screen && screen.offsetWidth > 0 && screen.offsetHeight > 0) {
    return { width: screen.offsetWidth, height: screen.offsetHeight };
  }
  return { width: termElem.offsetWidth, height: termElem.offsetHeight };
}

async function startTerminal(): Promise<void> {
  const stage = document.getElementById('stage');
  const wrap = document.getElementById('terminal-wrap');
  const elem = document.getElementById('terminal');
  if (!stage || !wrap || !elem) {
    return;
  }

  const cfg = readClientConfig();
  document.title = cfg.title;
  document.documentElement.lang = cfg.lang;
  if (cfg.theme.background) {
    document.documentElement.style.backgroundColor = cfg.theme.background;
    document.body.style.backgroundColor = cfg.theme.background;
  }

  const fixedGrid = cfg.cols > 0 && cfg.rows > 0;
  document.body.classList.toggle('mode-fixed', fixedGrid);
  document.body.classList.toggle('mode-fit', !fixedGrid);
  document.body.classList.toggle('no-scrollback', fixedGrid && cfg.scrollback === 0);

  await waitForFonts(cfg.fontSize, FONT_LOAD_TIMEOUT_MS);

  const termOptions: ConstructorParameters<typeof Terminal>[0] = {
    fontFamily: cfg.fontFamily,
    fontSize: cfg.fontSize,
    lineHeight: cfg.lineHeight,
    customGlyphs: true,
    rescaleOverlappingGlyphs: true,
    allowProposedApi: true,
    cursorStyle: cfg.cursorStyle,
    theme: cfg.theme,
  };
  if (fixedGrid) {
    termOptions.cols = cfg.cols;
    termOptions.rows = cfg.rows;
  }
  if (cfg.cursorBlink !== undefined) {
    termOptions.cursorBlink = cfg.cursorBlink;
  }
  if (cfg.scrollback !== undefined) {
    termOptions.scrollback = cfg.scrollback;
  }

  const term = new Terminal(termOptions);

  let fitAddon: FitAddon | null = null;
  if (!fixedGrid) {
    fitAddon = new FitAddon();
    term.loadAddon(fitAddon);
  }

  const unicode11Addon = new Unicode11Addon();
  term.loadAddon(unicode11Addon);
  term.unicode.activeVersion = '11';

  term.open(elem);
  attachWebglWithFallback(term, cfg.renderer);

  const queryScale = parseScaleQuery(window.location.search);
  let cellWidthPerPx = 0.5;
  let cellHeightPerPx = cfg.lineHeight;

  const updateMeasuredCellRatios = (): void => {
    if (!fixedGrid) {
      return;
    }
    const currentFs = term.options.fontSize ?? cfg.fontSize;
    if (currentFs <= 0) {
      return;
    }
    const { width, height } = measureScreenSize(elem);
    if (width > 0 && height > 0) {
      const measuredW = width / (cfg.cols * currentFs);
      const measuredH = height / (cfg.rows * currentFs);
      if (measuredW > 0.25 && measuredW < 1.2) {
        cellWidthPerPx = measuredW;
      }
      if (measuredH > 0.5 && measuredH < 2.5) {
        cellHeightPerPx = measuredH;
      }
    }
  };

  let layoutFrame = 0;
  const scheduleLayout = (): void => {
    if (layoutFrame !== 0) {
      return;
    }
    layoutFrame = window.requestAnimationFrame(() => {
      layoutFrame = 0;
      applyLayout();
    });
  };

  const applyLayout = (): void => {
    if (!fixedGrid) {
      fitAddon?.fit();
      return;
    }

    updateMeasuredCellRatios();
    const { width: vw, height: vh } = getViewportSize(stage);
    const plan = computeFixedGridLayout({
      viewportWidth: vw,
      viewportHeight: vh,
      cols: cfg.cols,
      rows: cfg.rows,
      scaleMode: cfg.scaleMode,
      scaleRatio: cfg.scaleRatio,
      queryScale,
      baseFontSize: cfg.fontSize,
      minFontSize: cfg.minFontSize,
      maxFontSize: cfg.maxFontSize,
      cellWidthPerPx,
      cellHeightPerPx,
    });

    const fontSizeChanged = term.options.fontSize !== plan.fontSize;
    if (fontSizeChanged) {
      term.options.fontSize = plan.fontSize;
      term.clearTextureAtlas();
    }

    // Measure actual untransformed DOM dimensions after fontSize update so
    // tiny viewports or browser minimum-font-size floors never clip the grid.
    const { width: actualW, height: actualH } = measureScreenSize(elem);
    const fillMultiplier =
      cfg.scaleMode === 'maximize'
        ? Math.min(1.0, Math.max(0.1, cfg.scaleRatio * (queryScale ?? 1.0)))
        : 1.0;
    const boundW = Math.min(vw, vw * fillMultiplier);
    const boundH = Math.min(vh, vh * fillMultiplier);
    const measuredScale =
      actualW > 0 && actualH > 0
        ? computeDownscaleFactor(boundW, boundH, actualW, actualH)
        : plan.cssScale;
    const finalScale = Math.min(1, fontSizeChanged ? Math.min(plan.cssScale, measuredScale) : measuredScale);

    if (finalScale < 0.999) {
      wrap.style.transform = `scale(${finalScale.toFixed(6)})`;
    } else {
      wrap.style.transform = '';
    }

    if (fontSizeChanged) {
      scheduleLayout();
    }
  };

  applyLayout();
  term.focus();

  if ('fonts' in document) {
    document.fonts.addEventListener('loadingdone', () => {
      term.clearTextureAtlas();
      scheduleLayout();
    });
  }

  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  const wsUrl = `${protocol}//${window.location.host}${cfg.wsPath}`;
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

  socket.onopen = () => {
    applyLayout();
    if (fixedGrid) {
      sendResize(cfg.rows, cfg.cols);
    } else {
      sendResize(term.rows, term.cols);
    }
  };

  socket.onmessage = (event: MessageEvent) => {
    if (event.data instanceof ArrayBuffer) {
      term.write(new Uint8Array(event.data));
    } else if (typeof event.data === 'string') {
      term.write(event.data);
    }
  };

  socket.onclose = () => {
    term.write(cfg.closeMessage);
  };

  term.onData((data: string) => {
    if (socket.readyState === WebSocket.OPEN) {
      socket.send(encoder.encode(data));
    }
  });

  if (!fixedGrid) {
    term.onResize(({ rows, cols }) => {
      sendResize(rows, cols);
    });
  }

  const resizeObserver = new ResizeObserver(() => {
    scheduleLayout();
  });
  resizeObserver.observe(stage);
  window.addEventListener('resize', scheduleLayout);
  window.visualViewport?.addEventListener('resize', scheduleLayout);
}

void startTerminal();
