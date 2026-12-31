'use client'

import { useEffect, useMemo, useRef, useState } from 'react'
import { MarkdownContent } from '@/components/markdown-content'
import { reportGroups, type ReportBlock, type ReportSection } from '@/lib/finding-report-content'
import { copyToClipboard } from '@/lib/clipboard'
import { Copy, ImageDown } from 'lucide-react'
import { saveBlobAsFile } from '@/lib/download'
import toast from 'react-hot-toast'
import styles from './report.module.css'

const reportMarkdownOptions = { allowImages: false } as const

async function saveEvidence(element: HTMLElement, zh: boolean) {
  try {
    const { default: render } = await import('html2canvas-pro')
    const scale = Math.min(2, 16000 / element.offsetHeight, 16000 / element.offsetWidth,
      Math.sqrt(16000000 / (element.offsetWidth * element.offsetHeight)))
    if (scale < 1) {
      toast.error(zh ? '报文过长，请复制报文。' : 'Message too long. Copy the text instead.')
      return
    }
    const canvas = await render(element, { scale, logging: false, backgroundColor: null })
    const png = await new Promise<Blob>((resolve, reject) => {
      canvas.toBlob(blob => blob ? resolve(blob) : reject(), 'image/png')
    })
    await saveBlobAsFile(png, 'http-evidence.png')
  } catch {
    toast.error(zh ? '保存图片失败' : 'Could not save image')
  }
}

// Keep evidence as plain React text, even when a response contains HTML.
function EvidenceLines({ content, http }: { content: string; http: boolean }) {
  const lines = content.split('\n')
  if (lines.length > 3000) return content
  return lines.map((line, index) => {
    const prefix = http
      ? line.match(/^(?:HTTP\/[\d.]+|[A-Z]+(?=\s)|[\w-]+:)/)?.[0]
      : line.match(/^(?:[\w.-]+(?=\s)|\s*"[^"]+":)/)?.[0]
    return <span className={styles.line} key={index}>
      {prefix && <span className="font-medium text-primary">{prefix}</span>}{line.slice(prefix?.length ?? 0)}{index < lines.length - 1 && '\n'}
    </span>
  })
}

export function ReportContent({ value, language, projectId, returnHref, section }: { section?: ReportSection; value: string; language: 'zh' | 'en'; projectId?: string; returnHref?: string }) {
  const zh = language === 'zh'
  const [copied, setCopied] = useState<string | null>(null)
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null)
  useEffect(() => () => { if (timer.current) clearTimeout(timer.current) }, [])
  const groups = useMemo(() => reportGroups(value, section), [section, value])
  const renderBlock = (block: ReportBlock, index: string) => {
    if (block.kind === 'markdown') return <MarkdownContent key={index} content={block.content} options={reportMarkdownOptions} projectId={projectId} returnHref={returnHref} />
    const http = block.language.toLowerCase() === 'http'
    return <figure key={index} className={styles.codeBlock}>
      <figcaption className={styles.codeHeader}>
        <span>{block.step && <span className="mr-2">{block.step}</span>}<span className={styles.codeLanguage}>{block.language}</span><span className={styles.codeCaption}>{block.recorded ? (zh ? '原始记录' : 'Recorded excerpt') : (zh ? '代码 / 原文' : 'Code / source')}</span></span>
        <div className="flex shrink-0 items-center gap-1">
          {http && <button type="button" onClick={event => {
            const pre = event.currentTarget.closest('figure')?.querySelector('pre')
            if (pre) void saveEvidence(pre, zh)
          }}><ImageDown className="size-3.5" />{zh ? '保存图片' : 'Save image'}</button>}
          <button type="button" aria-label={`${zh ? '复制代码块' : 'Copy code block'} ${index}`} onClick={async () => {
            if (!await copyToClipboard(block.content)) { toast.error(zh ? '复制失败' : 'Copy failed'); return }
            setCopied(index)
            if (timer.current) clearTimeout(timer.current)
            timer.current = setTimeout(() => setCopied(null), 1800)
          }}><Copy className="size-3.5" />{copied === index ? (zh ? '已复制' : 'Copied') : (http ? (zh ? '复制报文' : 'Copy message') : (zh ? '复制' : 'Copy'))}</button>
        </div>
      </figcaption>
      <pre tabIndex={0} className={block.recorded || http ? styles.recorded : undefined}><code><EvidenceLines content={block.content} http={http} /></code></pre>
    </figure>
  }

  return <div className={styles.content} data-section={section}>{groups.map((group, i) => {
    const body = group.blocks.map((block, j) => renderBlock(block, `${i + 1}.${j + 1}`))
    if (group.number) return <div key={i} className={styles.item}>
      <span className={styles.number}>{group.number}</span>
      <div className="min-w-0">{body}</div>
    </div>
    return <div key={i}>{body}</div>
  })}</div>
}
