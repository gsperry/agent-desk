import { memo, useMemo, type MouseEvent, type ReactNode } from 'react'
import ReactMarkdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { remarkBreaks } from './breaks'
import { linkTarget, slug } from '../model/fileview'
import { parsePathRef } from '../model/paths'
import { pathTitle, useOpenPath, wantsEditor } from '../session-context'
import { CodeBlock } from './CodeBlock'

interface HastNode {
  type: string
  value?: string
  tagName?: string
  properties?: Record<string, unknown>
  children?: HastNode[]
}

function textOf(node: HastNode): string {
  if (node.type === 'text') return node.value ?? ''
  return (node.children ?? []).map(textOf).join('')
}

const components: Components = {
  // Fenced code arrives as <pre><code class="language-x">; inline code is
  // a bare <code> and keeps the default rendering.
  pre({ node }) {
    const code = (node as HastNode | undefined)?.children?.find((c) => c.tagName === 'code')
    if (!code) return null
    const cls = code.properties?.className
    const classes = Array.isArray(cls) ? cls.map(String) : []
    const lang = classes.find((c) => c.startsWith('language-'))?.slice('language-'.length)
    return <CodeBlock code={textOf(code).replace(/\n$/, '')} lang={lang} />
  },
  code({ children }) {
    return <InlineCode>{children}</InlineCode>
  },
  a({ href, children }) {
    return <TranscriptLink href={href}>{children}</TranscriptLink>
  },
}

// TranscriptLink opens web links in the browser and file links in the
// viewer, as a file named in code does. A link that leads nowhere from
// here, such as a file a remote device may not read, is plain text: as an
// address it would point at Agent Desk's own server.
function TranscriptLink({ href, children }: { href?: string; children?: ReactNode }) {
  const opener = useOpenPath()
  const t = linkTarget('', href)
  if (t.kind === 'external') {
    return (
      <a href={t.href} target="_blank" rel="noreferrer noopener">
        {children}
      </a>
    )
  }
  if (t.kind !== 'file') return <>{children}</>
  if (!opener?.accepts(t.ref)) return <span title={t.ref.path}>{children}</span>
  return (
    <button
      type="button"
      className="path-link path-link-text"
      title={pathTitle(opener, t.ref)}
      onClick={(e) => {
        opener.open(t.ref, wantsEditor(e))
      }}
    >
      {children}
    </button>
  )
}

// InlineCode turns code that names a file into a link that opens it.
function InlineCode({ children }: { children?: ReactNode }) {
  const opener = useOpenPath()
  const text = typeof children === 'string' ? children : ''
  const ref = opener && text ? parsePathRef(text) : null
  if (!ref || !opener?.accepts(ref)) return <code>{children}</code>
  return (
    <button
      type="button"
      className="path-link"
      title={pathTitle(opener, ref)}
      onClick={(e) => {
        opener.open(ref, wantsEditor(e))
      }}
    >
      <code>{children}</code>
    </button>
  )
}

export const Markdown = memo(function Markdown({ text }: { text: string }) {
  return (
    <div className="markdown">
      <ReactMarkdown remarkPlugins={[remarkGfm, remarkBreaks]} components={components}>
        {text}
      </ReactMarkdown>
    </div>
  )
})

// headingIdPrefix keeps document heading ids apart from the app's own.
export const headingIdPrefix = 'doc-'

function heading(Tag: 'h1' | 'h2' | 'h3' | 'h4' | 'h5' | 'h6') {
  return function Heading({ node, children }: { node?: unknown; children?: ReactNode }) {
    return <Tag id={headingIdPrefix + slug(textOf(node as HastNode))}>{children}</Tag>
  }
}

// DocumentMarkdown shows a Markdown file. Unlike a reply, single line
// breaks join as Markdown means them, headings carry ids for #links, links
// go through onLink, and images show their description (the page loads
// no outside images).
export const DocumentMarkdown = memo(function DocumentMarkdown({ text, onLink }: { text: string; onLink: (href: string | undefined, e: MouseEvent<HTMLAnchorElement>) => void }) {
  const docComponents = useMemo<Components>(
    () => ({
      pre: components.pre,
      code: components.code,
      h1: heading('h1'),
      h2: heading('h2'),
      h3: heading('h3'),
      h4: heading('h4'),
      h5: heading('h5'),
      h6: heading('h6'),
      a({ href, children }) {
        return (
          <a
            href={href}
            onClick={(e) => {
              e.preventDefault()
              onLink(href, e)
            }}
          >
            {children}
          </a>
        )
      },
      img({ alt }) {
        return <span className="doc-image">{alt ? `[image: ${alt}]` : '[image]'}</span>
      },
    }),
    [onLink],
  )
  return (
    <div className="markdown document">
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={docComponents}>
        {text}
      </ReactMarkdown>
    </div>
  )
})
