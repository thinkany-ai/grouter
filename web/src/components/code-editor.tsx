import { useEffect, useRef } from "react"
import { Yace } from "yace"
import { code } from "yace/highlighters/code"
import { history, preserveIndent, tab } from "yace/plugins"

// Match bare URLs (e.g. the curl endpoint) before the default `//` comment rule eats them.
const extraRules = [{ type: "url", pattern: /https?:\/\/[^\s"'`\\]+/ }]

interface CodeEditorProps {
  value: string
  onChange?: (value: string) => void
  className?: string
}

export function CodeEditor({ value, onChange, className }: CodeEditorProps) {
  const hostRef = useRef<HTMLDivElement>(null)
  const editorRef = useRef<Yace | null>(null)
  const latestRef = useRef({ value, onChange })

  useEffect(() => {
    latestRef.current = { value, onChange }
  }, [value, onChange])

  useEffect(() => {
    if (!hostRef.current) return
    const editor = new Yace(hostRef.current, {
      value: latestRef.current.value,
      highlighters: [code(extraRules)],
      plugins: [history(), tab(), preserveIndent()],
      styles: { fontSize: "inherit", fontFamily: "inherit", lineHeight: "inherit" },
    })
    editor.onUpdate((next) => {
      const { value: current, onChange: emit } = latestRef.current
      if (next !== current) emit?.(next)
    })
    editorRef.current = editor
    return () => {
      editor.destroy()
      editorRef.current = null
    }
  }, [])

  useEffect(() => {
    const editor = editorRef.current
    if (editor && value !== editor.value) editor.update({ value })
  }, [value])

  return <div ref={hostRef} className={className} />
}
