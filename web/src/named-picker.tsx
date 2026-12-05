import { useState } from "react";
import { Field, Paged } from "./common";
import { Button, Input } from "./ui";

type NamedRow = { id: number; name?: string; title?: string };

// 选择只更新草稿 ID；同名对象仍独立，最终提交沿用现有确认接口。
// 仅展开时读取一页，避免每条署名加载完整身份列表。
export function NamedPicker({ path, kind, label, value, onChange, disabled, clearable = false }: {
  path: "/artists" | "/release-groups" | "/recordings";
  kind: string; label: string; value: string; onChange: (value: string) => void; disabled: boolean; clearable?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [search, setSearch] = useState("");
  const [choice, setChoice] = useState<NamedRow>();
  const name = (v: NamedRow) => v.name ?? v.title ?? "未知";
  return <div className="space-y-2">
    <Field label={label}><Input value={value} readOnly aria-readonly="true" placeholder="未选择" /></Field>
    {choice && String(choice.id) === value && <p className="text-sm">已选：{name(choice)}（#{choice.id}）</p>}
    <div className="flex flex-wrap gap-2"><Button type="button" variant="outline" disabled={disabled} onClick={() => setOpen(v => !v)}>{open ? "收起" + kind + "选择" : "选择" + kind}</Button>{clearable && <Button type="button" variant="outline" disabled={disabled || !value} onClick={() => { setChoice(undefined); onChange(""); }}>清除选择</Button>}</div>
    {open && <div className="rounded-md border border-border p-2 space-y-2">
      <div className="flex flex-wrap items-end gap-2"><Field label={"搜索" + kind}><Input value={query} disabled={disabled} onChange={e => setQuery(e.target.value)} onKeyDown={e => { if (e.key === "Enter") { e.preventDefault(); if (!disabled) setSearch(query.trim()); } }} /></Field><Button type="button" variant="outline" disabled={disabled} onClick={() => setSearch(query.trim())}>搜索{kind}</Button></div>
      <Paged<NamedRow> key={search} path={path + "?q=" + encodeURIComponent(search)} id={v => v.id} headers={["ID", "名称", "选择"]} cells={v => [v.id, name(v), <Button type="button" variant="outline" disabled={disabled || !Number.isSafeInteger(v.id) || v.id <= 0} onClick={() => { setChoice(v); onChange(String(v.id)); setOpen(false); }}>选择{kind}：{name(v)} (#{v.id})</Button>]} />
    </div>}
  </div>;
}
