import { memo, useEffect, useRef } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { wsUrl } from '../../utils/api';

export const TerminalSession = memo(function TerminalSession({ endpoint, background, foreground, cursor }) {
  const viewport = useRef(null);

  useEffect(() => {
    if (!endpoint) return;

    const element = viewport.current;
    const term = new Terminal({
      cursorBlink: true,
      fontSize: 13,
      fontFamily: 'monospace',
      theme: { background, foreground, cursor },
      scrollback: 5000,
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(element);

    let socket;
    let reconnectTimer;
    let resizeFrame;
    let lastSize;
    let canResize = false;
    let focused = false;
    const dimensions = () => ({
      cols: Math.min(term.cols, 512),
      rows: Math.min(term.rows, 256),
    });

    function sendResize() {
      if (!canResize || socket.readyState !== WebSocket.OPEN) return;
      const { cols, rows } = dimensions();
      if (lastSize.cols === cols && lastSize.rows === rows) return;
      const frame = new DataView(new ArrayBuffer(4));
      frame.setUint16(0, cols);
      frame.setUint16(2, rows);
      socket.send(frame.buffer);
      lastSize = { cols, rows };
    }

    function connect() {
      canResize = false;
      lastSize = dimensions();
      const query = new URLSearchParams(lastSize);
      socket = new WebSocket(wsUrl(`${endpoint}&${query}`));
      socket.binaryType = 'arraybuffer';

      socket.onopen = () => {
        if (!focused && element.clientWidth > 0) {
          focused = true;
          term.focus();
        }
      };

      socket.onmessage = ({ data }) => {
        if (typeof data === 'string') {
          term.write(data);
        } else {
          if (!canResize) {
            canResize = true;
            sendResize();
          }
          term.write(new Uint8Array(data));
        }
      };
      socket.onclose = () => {
        reconnectTimer = setTimeout(connect, 3000);
      };
    }

    const observer = new ResizeObserver(() => {
      if (resizeFrame !== undefined) return;
      resizeFrame = requestAnimationFrame(() => {
        resizeFrame = undefined;
        if (element.clientWidth === 0 || element.clientHeight === 0) return;
        const size = fit.proposeDimensions();
        if (!size || !Number.isFinite(size.cols) || !Number.isFinite(size.rows)) return;
        term.resize(Math.min(size.cols, 512), Math.min(size.rows, 256));
        if (socket) sendResize();
        else connect();
      });
    });
    observer.observe(element);

    const input = term.onData(data => {
      if (socket?.readyState === WebSocket.OPEN) socket.send(data);
    });

    return () => {
      observer.disconnect();
      cancelAnimationFrame(resizeFrame);
      clearTimeout(reconnectTimer);
      input.dispose();
      if (socket) {
        socket.onopen = socket.onmessage = socket.onclose = null;
        socket.close();
      }
      term.dispose();
    };
  }, [endpoint, background, foreground, cursor]);

  return (
    <div className="flex min-h-0 min-w-0 flex-1 overflow-hidden p-2" style={{ background }}>
      <div ref={viewport} className="min-h-0 min-w-0 flex-1 overflow-hidden" />
    </div>
  );
});
