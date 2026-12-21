// Thin React wrapper around monaco-editor (the reference app used
// react-monaco-editor; bare package avoids that extra dependency).
import { useEffect, useRef } from "react";
import * as monaco from "monaco-editor";

export function MonacoEditor({
  value,
  onChange,
  onEditorDidMount,
}: {
  value: string;
  onChange: (value: string) => void;
  onEditorDidMount?: (editor: monaco.editor.IStandaloneCodeEditor) => void;
}) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const editorRef = useRef<monaco.editor.IStandaloneCodeEditor | null>(null);
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;
  const mountRef = useRef(onEditorDidMount);
  mountRef.current = onEditorDidMount;

  useEffect(() => {
    if (!containerRef.current || editorRef.current) return;
    const editor = monaco.editor.create(containerRef.current, {
      value,
      language: "anarchy",
      theme: "vs-dark",
      automaticLayout: true,
      minimap: { enabled: false },
      fontSize: 14,
      scrollBeyondLastLine: false,
    });
    editor.onDidChangeModelContent(() => {
      onChangeRef.current(editor.getValue());
    });
    editorRef.current = editor;
    mountRef.current?.(editor);
    return () => {
      editor.dispose();
      editorRef.current = null;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Push external value changes in without clobbering local edits.
  useEffect(() => {
    const editor = editorRef.current;
    if (editor && value !== editor.getValue()) {
      editor.setValue(value);
    }
  }, [value]);

  return <div ref={containerRef} style={{ height: "100%" }} />;
}