import { h } from 'vue'
import { ElMessage } from 'element-plus'
import { t } from '../i18n'

const CLOSABLE = { showClose: true, duration: 5000, offset: 50 }

type Msg = (m: string) => void

const msgKind =
  (kind: 'success' | 'error' | 'warning' | 'info'): Msg =>
  (m) =>
    ElMessage[kind]({ message: m, ...CLOSABLE })

export const msg = {
  // Toast with an inline undo action (connection delete undo). The no-drag
  // span wrapper is load-bearing on macOS frameless windows (see copyable).
  undoable(m: string, undo: () => void) {
    ElMessage({
      message: h('span', { style: 'display:inline-flex;align-items:center;gap:0.75rem;--wails-draggable:no-drag' }, [
        h('span', null, m),
        h('button', {
          style: 'border:none;background:transparent;color:var(--accent);cursor:pointer;padding:0;font-size:inherit',
          onClick: undo,
        }, t('common.undo')),
      ]),
      showClose: true,
      duration: 6000,
      offset: 50,
    })
  },
  success: msgKind('success'),
  error: msgKind('error'),
  warning: msgKind('warning'),
  info: msgKind('info'),
  // Stays until closed so a long path can be read and copied. The message is
  // wrapped in a span with inline no-drag so the WKWebView hands mouse events
  // back to the DOM instead of initiating a window drag on macOS frameless
  // windows. CSS customClass alone isn't enough — the mousedown lands on a
  // text node inside .el-message__content and Wails walks up to find no-drag;
  // an inline style on the immediate parent is the most reliable target. The
  // msg-copyable class lets the focus guard and right-click menu target it.
  copyable(m: string, type: 'success' | 'info' | 'warning' | 'error' = 'success') {
    const safe = m.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
    ElMessage({
      dangerouslyUseHTMLString: true,
      message: `<span style="--wails-draggable:no-drag;user-select:text;-webkit-user-select:text;cursor:text">${safe}</span>`,
      type,
      showClose: true,
      duration: 0,
      offset: 56,
      customClass: 'msg-copyable',
    })
  },
}
