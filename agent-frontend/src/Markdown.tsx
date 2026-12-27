import React from 'react';

function highlight(line: string, lang: string): React.ReactNode[] {
  const parts: React.ReactNode[] = [];
  const pattern = /("(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|`(?:[^`])*`|<\/?[a-zA-Z][^>]*>|\b(?:function|const|let|var|return|if|else|for|import|from|export|type|interface|package|defer|struct|SELECT|FROM|WHERE|GROUP|ORDER|BY|AS|AND|OR|public|private|class|def)\b|\b\d+(?:\.\d+)?\b)/g;
  let last = 0;
  let match: RegExpExecArray | null;
  let key = 0;
  while ((match = pattern.exec(line)) !== null) {
    if (match.index > last) parts.push(line.slice(last, match.index));
    const token = match[0];
    const cls = token.startsWith('<') ? 'tok-tag'
      : /^["'`]/.test(token) ? 'tok-str'
      : /^\d/.test(token) ? 'tok-num' : 'tok-kw';
    parts.push(<span key={key++} className={`${cls} lang-${lang || 'plain'}`}>{token}</span>);
    last = match.index + token.length;
  }
  if (last < line.length) parts.push(line.slice(last));
  return parts;
}

function renderInline(text: string): React.ReactNode[] {
  const nodes: React.ReactNode[] = [];
  const re = /(\*\*[^*]+\*\*|`[^`]+`)/g;
  let last = 0;
  let match: RegExpExecArray | null;
  let key = 0;
  while ((match = re.exec(text)) !== null) {
    if (match.index > last) nodes.push(text.slice(last, match.index));
    const tok = match[0];
    if (tok.startsWith('**')) nodes.push(<strong key={key++}>{tok.slice(2, -2)}</strong>);
    else nodes.push(<code key={key++} className="inline-code">{tok.slice(1, -1)}</code>);
    last = match.index + tok.length;
  }
  if (last < text.length) nodes.push(text.slice(last));
  return nodes;
}

function Table({ rows }: { rows: string[][] }) {
  if (rows.length === 0) return null;
  const [header, ...body] = rows;
  return (
    <div className="md-table-wrap">
      <table className="md-table">
        <thead><tr>{header.map((h, i) => <th key={i}>{h.trim()}</th>)}</tr></thead>
        <tbody>
          {body.map((r, ri) => (
            <tr key={ri}>{r.map((c, ci) => <td key={ci}>{c.trim()}</td>)}</tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export default function Markdown({ text }: { text: string }) {
  const lines = (text || '').replace(/\r\n/g, '\n').split('\n');
  const blocks: React.ReactNode[] = [];
  let i = 0;
  let key = 0;

  while (i < lines.length) {
    const line = lines[i];

    if (line.trim().startsWith('```')) {
      const lang = line.trim().slice(3).toLowerCase();
      const code: string[] = [];
      i++;
      while (i < lines.length && !lines[i].trim().startsWith('```')) {
        code.push(lines[i]);
        i++;
      }
      i++;
      if (lang === 'diff') {
        blocks.push(
          <pre key={key++} className="md-code md-diff">
            {code.map((ln, idx) => (
              <div key={idx} className={ln.startsWith('+') && !ln.startsWith('+++') ? 'diff-add'
                : ln.startsWith('-') && !ln.startsWith('---') ? 'diff-del'
                : ln.startsWith('@@') ? 'diff-hunk' : 'diff-ctx'}>
                {ln || ' '}
              </div>
            ))}
          </pre>
        );
      } else {
        blocks.push(
          <pre key={key++} className="md-code">
            <div className="code-lang">{lang || 'text'}</div>
            {code.map((ln, idx) => <div key={idx} className="code-line">{highlight(ln, lang).length ? highlight(ln, lang) : ' '}</div>)}
          </pre>
        );
      }
      continue;
    }

    if (line.trim().startsWith('|') && i + 1 < lines.length && /^\s*\|[\s:|-]+\|\s*$/.test(lines[i + 1])) {
      const tableRows: string[][] = [];
      const parseRow = (s: string) => s.trim().replace(/^\|/, '').replace(/\|$/, '').split('|');
      tableRows.push(parseRow(line));
      i += 2;
      while (i < lines.length && lines[i].trim().startsWith('|')) {
        tableRows.push(parseRow(lines[i]));
        i++;
      }
      blocks.push(<Table key={key++} rows={tableRows} />);
      continue;
    }

    if (line.startsWith('### ')) { blocks.push(<h4 key={key++}>{renderInline(line.slice(4))}</h4>); i++; continue; }
    if (line.startsWith('## ')) { blocks.push(<h3 key={key++}>{renderInline(line.slice(3))}</h3>); i++; continue; }
    if (line.startsWith('# ')) { blocks.push(<h2 key={key++}>{renderInline(line.slice(2))}</h2>); i++; continue; }
    if (line.startsWith('> ')) { blocks.push(<blockquote key={key++}>{renderInline(line.slice(2))}</blockquote>); i++; continue; }
    if (/^\s*[-*] /.test(line)) {
      const items: string[] = [];
      while (i < lines.length && /^\s*[-*] /.test(lines[i])) {
        items.push(lines[i].replace(/^\s*[-*] /, ''));
        i++;
      }
      blocks.push(<ul key={key++}>{items.map((it, idx) => <li key={idx}>{renderInline(it)}</li>)}</ul>);
      continue;
    }
    if (line.trim() === '') { i++; continue; }
    const para: string[] = [];
    while (i < lines.length && lines[i].trim() !== '' && !lines[i].trim().startsWith('```')
      && !lines[i].startsWith('#') && !lines[i].startsWith('> ') && !/^\s*[-*] /.test(lines[i])) {
      para.push(lines[i]);
      i++;
    }
    blocks.push(<p key={key++}>{renderInline(para.join(' '))}</p>);
  }
  return <div className="md-body">{blocks}</div>;
}
