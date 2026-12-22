import json,os,html
os.chdir(os.path.join(os.path.dirname(os.path.abspath(__file__)),'..')); os.makedirs('sk',exist_ok=True)
INDEX=[]
def ic(n,s=''): return f'<svg class="i" {s} aria-hidden="true"><use href="#ph-{n}"/></svg>'
def S(n): return '/admin/s/'+n
def P(n): return '/p/'+n
def btn(t,k='secondary',i=None,href=None,x=''):
    c=f'class="btn btn-{k}" {x}'; b=(ic(i) if i else '')+t
    return f'<a {c} href="{href}">{b}</a>' if href else f'<button type="button" {c}>{b}</button>'
def acts(*b): return '<div class="btns">'+''.join(b)+'</div>'
def card(body,title='',sub='',right='',x=''):
    h=f'<div class="card-head"><span class="card-title">{title}</span>{right}</div>' if title else ''
    return f'<div class="card elev-sm" {x}>{h}{"<p class=card-body style=flex:none>"+sub+"</p>" if sub else ""}{body}</div>'
def field(l,c,hint='',err=''):
    return f'<label class="field{" bad" if err else ""}"><span>{l}</span>{c}'+(f'<span class="form-error">{ic("warning-circle")}<span>{err}</span></span>' if err else '')+(f'<span class="form-hint">{hint}</span>' if hint else '')+'</label>'
def inp(v='',ph='',t='text',x=''): return f'<input class="input" type="{t}" value="{html.escape(v)}" placeholder="{html.escape(ph)}" {x}>'
def area(v='',rows=5): return f'<textarea class="input" rows="{rows}">{html.escape(v)}</textarea>'
def sel(*o,on=0): return '<select class="input">'+''.join(f'<option{" selected" if i==on else ""}>{x}</option>' for i,x in enumerate(o))+'</select>'
def note(t,i='warning',a=''): return f'<div class="notice">{ic(i)}<span>{t}</span>{a}</div>'
def done(t,a=''): return note(t,'check-circle',a)
def head(t,sub='',right='',tag=''): return f'<div class="page-head"><h4>{t}</h4>{tag}'+(f'<span class="muted" style="font-size:13px">{sub}</span>' if sub else '')+(f'<div class="actions">{right}</div>' if right else '')+'</div>'
def empty(i,t,p,*b): return f'<div class="card elev-sm empty"><span class="empty-icon">{ic(i)}</span><h3>{t}</h3><p>{p}</p>'+(acts(*b) if b else '')+'</div>'
def tag(t,k='neutral',i=None): return f'<span class="tag tag-{k} tag-sm nowrap">{ic(i) if i else ""}{t}</span>'
def table(hs,rows):
    th=''.join(f'<th>{h}</th>' for h in hs)
    return '<div class="table-wrap"><table class="table t-stack"><thead><tr>'+th+'</tr></thead><tbody>'+''.join('<tr>'+''.join(f'<td data-label="{h}">{c}</td>' for h,c in zip(hs,r))+'</tr>' for r in rows)+'</tbody></table></div>'
def who(n,e,extra=''): return f'<div class="who"><span class="avatar" aria-hidden="true">{n[0]}</span><div><div class="n">{n}{extra}</div><div class="from-email">{e}</div></div></div>'
def tabs(items,on): return '<nav class="filterline" aria-label="Sections">'+''.join(f'<a class="chip{" on" if t==on else ""}" href="{h}"{" aria-current=page" if t==on else ""}>{t}</a>' for t,h in items)+'</nav>'
def toggle(l,hint='',on=False,x=''): return f'<label class="toggle"><input type="checkbox" {"checked" if on else ""} {x}><span class="track"></span><span><span class="toggle-label">{l}</span>'+(f'<span class="toggle-hint" style="display:block">{hint}</span>' if hint else '')+'</span></label>'
def check(l,hint='',on=False,typ='checkbox',name='c'): return f'<label class="pick"><input type="{typ}" name="{name}" {"checked" if on else ""}><span><strong>{l}</strong>{"<small>"+hint+"</small>" if hint else ""}</span></label>'
def seg(*o,on=0,name='s'): return '<div class="seg" role="group">'+''.join(f'<label class="seg-opt"><input type="radio" name="{name}" {"checked" if i==on else ""}><span>{x}</span></label>' for i,x in enumerate(o))+'</div>'
def stats(*xs): return '<div class="row">'+''.join(f'<div class="card elev-sm stat"><div class="stat-value{" stat-accent" if len(x)>3 else ""}">{x[1]}</div><div class="stat-label">{x[0]}</div><div class="stat-sub">{x[2]}</div></div>' for x in xs)+'</div>'
def usage(l,n,of,w=None,txt=None,full=False): 
    p=w if w is not None else min(100,round(n*100/of))
    return f'<div class="use{" full" if full else ""}"><div class="use-top"><span>{l}</span><span>{txt or f"{n:,} of {of:,}"}</span></div><div class="bar" role="img" aria-label="{p}% used"><i style="width:{p}%"></i></div></div>'
def two(a,b): return f'<div class="row"><div class="col-main">{a}</div><div class="col-side">{b}</div></div>'
def stack(*a): return '<div class="stack">'+''.join(a)+'</div>'
def narrow(*a): return '<div class="stack narrow">'+''.join(a)+'</div>'
def code(t,id='c',copy='Copy',copied=False): return f'<div class="copybox"><pre class="code" id="{id}">{html.escape(t)}</pre><button class="btn btn-ghost" type="button" data-copy="#{id}">{ic("check" if copied else "copy")}<span class="copy-label">{"Copied" if copied else copy}</span></button></div>'
def modal(title,body,*b): return f'<div class="backdrop"></div><div class="modal" role="alertdialog" aria-modal="true" aria-label="{title}"><h3>{title}</h3>{body}{acts(*b)}</div>'
def facts(*kv): return '<div class="field-grid">'+''.join(f'<div class="field-key">{k}</div><div class="field-val">{v}</div>' for k,v in kv)+'</div>'
def rows(*r): return '<div class="lines">'+''.join(f'<div class="line">{x}</div>' for x in r)+'</div>'
BRAND='<a class="bare-brand" href="#"><span class="brand-mark"><svg class="i"><use href="#ph-tray-arrow-down"/></svg></span><span class="brand-word">Formward</span></a>'
def bare(*a,w=400,foot=''): return f'<main class="bare"><div style="width:min({w}px,100%)">{BRAND}<div class="card elev-md">{"".join(a)}</div>{"<p class=bare-foot>"+foot+"</p>" if foot else ""}</div></main>'
def big(i,t,p): return f'<div class="big"><span class="empty-icon">{ic(i)}</span><h3>{t}</h3><p>{p}</p></div>'
def page(batch,name,label,body,title='',active='',layout='app',actions='',where='both',crumb=''):
    open(f'sk/{name}.html','w').write(json.dumps(dict(Title=title,Active=active,Layout=layout,Actions=actions,Crumb=crumb))+'\n'+body)
    INDEX.append((batch,name,label,layout,where))
def save(n): json.dump(INDEX,open(f'gen/index{n}.json','w'))
