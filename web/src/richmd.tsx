import { toJsxRuntime } from 'hast-util-to-jsx-runtime'
import cpp from 'highlight.js/lib/languages/cpp'
import java from 'highlight.js/lib/languages/java'
import javascript from 'highlight.js/lib/languages/javascript'
import python from 'highlight.js/lib/languages/python'
import { createLowlight } from 'lowlight'
import { memo } from 'react'
import { Fragment, jsx, jsxs } from 'react/jsx-runtime'
import Markdown, { type Components } from 'react-markdown'
import remarkGfm from 'remark-gfm'

// Full Markdown for theory pages, which he or Claude writes. (The built-in
// lessons use the smaller md.tsx, which hides Java code on purpose.)
//
// The text can come from outside the app, so nothing here ever produces HTML
// from it: react-markdown builds React elements, shows raw HTML as text, and
// drops links like javascript:. Don't add rehype-raw.

const lowlight = createLowlight({ java, python, cpp, javascript })

const components: Components = {
  // The page title is the h2 above.
  h1: ({ children }) => <h3 className="md-h3">{children}</h3>,
  h2: ({ children }) => <h3 className="md-h3">{children}</h3>,
  h3: ({ children }) => <h4 className="md-h4">{children}</h4>,
  h4: ({ children }) => <h5 className="md-h4">{children}</h5>,
  h5: ({ children }) => <h6 className="md-h4">{children}</h6>,
  h6: ({ children }) => <h6 className="md-h4">{children}</h6>,
  ul: ({ children }) => <ul className="md-list">{children}</ul>,
  ol: ({ children, start }) => <ol className="md-list" start={start}>{children}</ol>,
  a: ({ href, children }) => <a href={href} target="_blank" rel="noreferrer">{children}</a>,
  // A picture would be fetched from someone else's server just by opening the page.
  img: ({ src, alt }) => <a href={typeof src === 'string' ? src : undefined} target="_blank" rel="noreferrer">{alt || 'Image'}</a>,
  table: ({ children }) => <div className="md-table-wrap" tabIndex={0}><table className="md-table">{children}</table></div>,
  // tabIndex lets the keyboard scroll a wide block.
  pre: ({ children }) => <pre className="md-code" tabIndex={0}>{children}</pre>,
  code: ({ className, children }) => {
    const lang = /language-([\w+-]+)/.exec(className ?? '')?.[1].toLowerCase()
    if (!lang || !lowlight.registered(lang)) return <code>{children}</code>
    const tree = lowlight.highlight(lang, String(children).replace(/\n$/, ''))
    return <code>{toJsxRuntime(tree, { Fragment, jsx, jsxs })}</code>
  },
}

export const RichMarkdown = memo(function RichMarkdown({ source }: { source: string }) {
  return (
    <div className="md rich">
      <Markdown remarkPlugins={[remarkGfm]} components={components}>{source}</Markdown>
    </div>
  )
})
