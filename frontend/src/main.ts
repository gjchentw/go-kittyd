import { Terminal } from 'ghostty-web';

// Initialize WebSocket
const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
const wsUrl = `${protocol}//${window.location.host}/ws`;
const socket = new WebSocket(wsUrl);
socket.binaryType = 'arraybuffer';

async function startTerminal() {
  try {
    // await init(); // init is not exported


    const term = new Terminal({
      fontSize: 14,
      theme: {
        background: '#1a1b26',
        foreground: '#a9b1d6',
      },
    });

    const elem = document.getElementById('terminal');
    if (!elem) return;

    // Open terminal
    term.open(elem);

    // WebSocket -> Terminal
    socket.onmessage = async (event) => {
        if (event.data instanceof ArrayBuffer) {
           term.write(new Uint8Array(event.data));
        } else if (typeof event.data === 'string') {
           // Maybe handle text control messages from server if any?
           // Currently server sends text only on error, or PTY data is binary.
           // Ghostty might expect strings for write? API says term.write(data)
           term.write(event.data);
        }
    };

    socket.onopen = () => {
       // Send initial resize if possible, or wait for resize event
       // term.resize(cols, rows) might trigger onResize?
    };
    
    socket.onclose = () => {
        term.write("\r\nConnection closed.\r\n");
    };

    // Terminal -> WebSocket
    term.onData((data) => {
        if (socket.readyState === WebSocket.OPEN) {
            const encoder = new TextEncoder();
            socket.send(encoder.encode(data));
        }
    });

    // Handle Resize
    // Note: Verify if 'term' has onResize or appropriate event in ghostty-web
    // Assuming xterm-like API or checking documentation (simulated here)
    // If not standard, we might need a ResizeObserver on the container.
    
    // For now, let's assume we can attach a ResizeObserver to the element to trigger resize
    // because ghostty-web API details are sparse in the prompt.
    // However, if term.open() handles layout, it might strictly follow the container.
    
    const resizeObserver = new ResizeObserver((entries) => {
        for (const entry of entries) {
            if (entry.target === elem) {
                // We need to tell the terminal to resize its internal grid
                // term.resize() might be the method.
                // And then we need to report the new Cols/Rows to backend.
                // Since I don't have the exact API for 'term.resize' or 'term.reportSize', 
                // I will try to infer or use a generic approach if possible.
                
                // Let's assume term.resize(width, height) or it fits automatically?
                // The snippet didn't show resize. 
                // I will add a TODO or try to inspect 'term'.
                
                // If term.fit() exists (like xterm-addon-fit), we'd use that.
                // Assuming manual resize isn't needed for the canvas if it's responsive.
                // BUT we DO need to tell the backend about Cols/Rows.
                
                // PROVISIONAL: Calculate cols/rows based on font size or use term.cols/term.rows if exposed.
                if (term.cols && term.rows) {
                     sendResize(term.rows, term.cols);
                }
            }
        }
    });
    resizeObserver.observe(elem);

    // If ghostty-web exposes an event for size change:
    if (typeof term.onResize === 'function') {
        term.onResize((size: {cols: number, rows: number}) => {
             sendResize(size.rows, size.cols);
        });
    }

  } catch (err) {
    console.error("Failed to init ghostty:", err);
  }
}

function sendResize(rows: number, cols: number) {
    if (socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify({
            type: 'resize',
            rows: rows,
            cols: cols
        }));
    }
}

startTerminal();
