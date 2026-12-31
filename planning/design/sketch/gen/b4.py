from kit import *
from mail import email
def pg(n,l,b,**k): page(4,n,l,b,**k)
U=dict(title='Users',active='users',where='self-hosted')
AU=btn('Add user','primary','plus',S('settings.newuser.empty'))
ut=lambda *r: card(table(['User','Added',''],r))
yu=[who('admin','Owner',' '+tag('you')),'Nov 3, 2026','']; ou=lambda n,d:[who(n,'Can do everything'),d,f'<span style="display:block;text-align:right">{btn("Remove","quiet",href=S("settings.users.remove"))}</span>']
UH=head('Users','Everyone who can sign in here.')
pg('settings.users.only','Only you',UH+narrow(ut(yu)),actions=AU,**U); pg('settings.users.several','Several',UH+narrow(ut(yu,ou('omar','Dec 1, 2026'),ou('mina','Dec 12, 2026'))),actions=AU,**U)
pg('settings.users.remove','Remove: confirm',UH+narrow(ut(yu,ou('omar','Dec 1, 2026'),ou('mina','Dec 12, 2026')))+modal('Remove omar?','<p>They are signed out at once and can\'t sign in again.</p>',btn('Remove','primary'),btn('Cancel',href=S('settings.users.several'))),actions=AU,**U)
nu=lambda n='',e='',p='': head('Add a user','They can do everything you can.')+narrow(card(field('User name',inp(n),err=e)+field('Password',inp(t='password'),'At least 12 characters. They can change it later.' if not p else '',p)),acts(btn('Add user','primary','plus'),btn('Cancel',href=S('settings.users.several'))))
pg('settings.newuser.empty','Empty',nu(),**{**U,'title':'Add a user'}); pg('settings.newuser.errors','With errors',nu('omar','There is already a user with this name.','Too short. Use at least 12 characters.'),**{**U,'title':'Add a user'})
AC=dict(title='Your account',active='account',crumb='System')
def acc(e='',hostedv=False,top=''):
    pw=card(field('Current password',inp(t='password'),err=e)+field('New password',inp(t='password'),'At least 12 characters.')+field('The same password again',inp(t='password'))+acts(btn('Save password','primary')),'Password','A new password signs you out on every device, this one too.')
    em=card(field('Email',inp('ada@boxworks.example',t='email'),'We send a link to the new address first.')+acts(btn('Change email','primary')),'Email')
    dl=card(f'<div>{btn("Delete my account","danger","trash",S("account.delete.confirm"))}</div>','Delete your account','You leave every organization you are in.')
    return top+head('Your account','Signed in as <strong>'+('ada@boxworks.example' if hostedv else 'admin')+'</strong>')+narrow(*([em,pw,dl] if hostedv else [pw]))
pg('settings.account.self','Self-hosted',acc(),where='self-hosted',**AC); pg('settings.account.hosted','Hosted, with email',acc(hostedv=True),where='hosted',**AC)
pg('settings.account.errors','With an error',acc('This is not your current password.'),where='self-hosted',**AC); pg('settings.account.done','Email changed',acc(hostedv=True,top=done('Open the link we sent to ada@northstudio.example to finish.')),where='hosted',**AC)
# tokens
T=dict(title='API tokens',active='tokens')
NT=btn('New token','primary','plus',S('settings.newtoken.empty'))
rv=lambda t='Revoke': f'<span style="display:block;text-align:right">{btn(t,"quiet")}</span>'
tk=card(table(['Name','May','Forms','Last used','Until',''],[['<strong>Morning summary</strong>','read','All','2 hours ago','No end',rv()],['<strong>Message sorter</strong>','read, tag','Quote request','Yesterday','Mar 1, 2027',rv()],['<strong>Old laptop</strong>','read, write','Contact','Never',tag('ended'),rv()]]),'Tokens')
ap=card(table(['App','May','Forms','Connected','Last used',''],[['<strong>Claude</strong><span class="from-email" style="display:block">claude.ai</span>','read, write','All','Dec 3','Just now',rv('Disconnect')]]),'Connected apps')
TH=head('API tokens','What your agents and apps may do here.')
pg('settings.tokens.none','None yet',TH+empty('lock-key','No agent has access','Make a token, or connect an app to <code>/mcp</code> and approve it here.',btn('New token','primary','plus',S('settings.newtoken.empty')),btn('See the skills','secondary','robot',S('settings.skills.on'))),**T)
pg('settings.tokens.filled','Filled',TH+stack(tk,ap),actions=NT,**T)
pg('settings.tokens.made','Just made, shown once',done('Token made. Copy it now, it is shown only once.')+TH+stack(card(code('dsf_example_not_a_real_token','tok')+'<hr class="hr">'+facts(('Address','https://forms.example.com/mcp'),('Send it as','<code>Authorization: Bearer …</code>')),'Message sorter'),tk),actions=NT,**T)
pg('settings.tokens.off','Agents switched off (self-hosted)',TH+note('Agents are switched off on this server, so these tokens do nothing. Set <code>MCP_ENABLED=true</code> to turn them on.')+tk,where='self-hosted',**T)
LIM=lambda t,p,i,b='See plans': f'<div class="limit">{ic(i)}<div><strong>{t}</strong><p>{p}</p></div>{btn(b,"primary",href=S("plan.choose.upgrade"))}</div>'
pg('settings.tokens.plan','Not in the plan (hosted)',TH+LIM('Agents are not in your plan','Upgrade to let an agent read, sort and set up your forms.','robot'),where='hosted',**T)
SC=lambda on=('read',): '<div class="field"><span>What it may do</span>'+''.join(check(n,h+(f' {tag("new","blue")}' if new else ''),n.lower().split()[0] in on) for n,h,new in [('Read','Every message in the forms below. The one an attacker wants most.',0),('Write','Mark as read or as spam, and add block rules.',0),('Delete','Delete messages for good.',0),('Tag','Add and remove tags. An action can start from a tag.',0),('Set up forms','Create and edit forms, their actions and freebies.',0)])+'</div>'
FO=lambda none=False: '<div class="field"><span>Which forms</span>'+check('All forms','The ones you add later too.',False,'radio','f')+check('Only the ones I choose','It can\'t see the others at all.',True,'radio','f')+('<p class="form-hint" style="margin-left:30px">No forms yet, so it will reach every form you create.</p>' if none else '<div class="sub">'+check('Quote request','',True)+check('Contact')+check('Price list')+'</div>')+'</div>'
def nt(n='',e='',none=False,on=('read',)): return head('New token','Give it only what it needs.')+narrow(card(field('Name',inp(n,'Morning summary'),'So you know which one to revoke.' if not e else '',e)+SC(on)+FO(none)+field('Until',sel('No end','30 days','90 days','1 year'))),acts(btn('Make the token','primary','plus',S('settings.tokens.made')),btn('Cancel',href=S('settings.tokens.filled'))))
N={**T,'title':'New token'}
pg('settings.newtoken.empty','Empty',nt(),**N); pg('settings.newtoken.errors','With an error',nt(e='Type a name.'),**N); pg('settings.newtoken.noforms','No forms yet',nt(none=True),**N); pg('settings.newtoken.new','The new permissions picked',nt('Message sorter',on=('read','tag','set')),**N)
def appr(org='',err=''): return bare(f'<h4>Let <strong>Claude</strong> in?</h4><p>It acts as <strong>{"ada@boxworks.example" if org else "admin"}</strong>. After this you go back to <strong>claude.ai</strong>.</p>',err,org,SC(),FO(),acts(btn('Allow','primary'),btn('Don\'t allow')),w=520,foot='You can disconnect it at any time in API tokens.')
A=dict(title='Let an app in',layout='bare')
pg('settings.approve.normal','Normal',appr(),**A); pg('settings.approve.errors','With an error',appr(err=note('Pick at least one thing it may do.')),**A)
pg('settings.approve.org','Which organization (hosted)',appr(org=field('Organization',sel('Boxworks','North Studio'),'It can\'t see your other organizations.')),where='hosted',**A)
pg('settings.approve.nottrusted','Not trusted',bare(big('warning-circle','We stopped this','This app sent an address that does not belong to it, so we did not let it in. Start again from the app.')),**A)
# skills
SK=[('shield-check','Spam that learns','Looks through your quarantine, suggests block rules and says why. It adds only the ones you agree to.','spam-review'),('list-numbers','Sort by intent','Tags each new message, such as sales lead or support, so an action can follow.','sort-by-intent'),('plus-circle','Build a form','Say what you need, and get the form with its actions and freebie.','build-a-form')]
def skills(on): return head('Agent skills','Ready-made jobs for your own agent. They use your access token.')+('' if on else note('Agents are switched off on this server. Set <code>MCP_ENABLED=true</code> first.'))+'<div class="skills">'+''.join(card(f'<div class="skill"><span class="step-i">{ic(i)}</span><p>{p}</p></div>'+(acts(btn('Copy for Claude','primary','copy'),btn('Download','secondary','download-simple')) if on else ''),t) for i,t,p,c in SK)+'</div>'+(card('<ol class="when"><li><strong>1. Give it access</strong>Make a token, or connect your agent and approve it.</li><li><strong>2. Add the skill</strong>Paste it into your agent, or put the file in its skills folder.</li><li><strong>3. Ask for it</strong>"Go through my quarantine."</li></ol>','How to add one') if on else '')
K=dict(title='Agent skills',active='skills')
pg('settings.skills.on','Agents on',skills(True),**K); pg('settings.skills.off','Agents switched off (self-hosted)',skills(False),where='self-hosted',**K)
# domain, branding, analytics
OT=[('General',S('org.settings.owner')),('Your own domain',S('settings.domain.none')),('Branding',S('settings.branding.hosted')),('Data',S('org.export.ready'))]
D=dict(title='Organization',active='org',where='hosted'); dm=lambda b,t='':t+head('Boxworks','You are the owner.')+tabs(OT,'Your own domain')+narrow(b)
DW='Your forms get an address on your own site, like <strong>forms.boxworks.example</strong>. The old addresses keep working.'
dns=lambda r: table(['Type','Name','Value',''],[['CNAME','<code>forms</code>','<code>domains.example.com</code>',r]])
pg('settings.domain.none','None',dm(card(field('Domain',inp(ph='forms.boxworks.example'))+acts(btn('Add domain','primary','plus',S('settings.domain.waiting'))),'Your own domain',DW)),**D)
pg('settings.domain.waiting','Waiting',dm(card('<p>Add this where you bought the domain, then check it. It can take an hour.</p>'+dns(tag('not found yet'))+acts(btn('Check again','primary'),btn('Remove','quiet')),'forms.boxworks.example',right=tag('waiting','neutral','clock'))),**D)
pg('settings.domain.working','Working',dm(card(facts(('Your forms are at','https://forms.boxworks.example/f/…'),('Working since','December 4, 2026'))+acts(btn('Remove','danger','trash')),'forms.boxworks.example',right=tag('working','blue','check'))),**D)
pg('settings.domain.stopped','Stopped working',dm(card('<p>The record below is gone. Forms that use this address don\'t work until you add it again. Your other addresses still do.</p>'+dns(tag('missing','outline','warning'))+acts(btn('Check again','primary'),btn('Remove','quiet')),'forms.boxworks.example',right=tag('stopped','outline','warning')),note('forms.boxworks.example stopped working today at 14:20.')),**D)
pv='<div class="panel-box" style="text-align:center;margin-top:10px"><p style="margin:0"><strong>Thanks, that came through</strong></p><p class="muted" style="margin:4px 0 0">%s</p></div>'
br=lambda on,dis='': card(toggle('Show "Made with Formward"','On the thank-you page, the ready-made form and the emails to your visitors.',on,dis)+pv%('Made with Formward' if on else 'You can close this page.'),'Branding')
SN=[('Branding',S('settings.branding.on')),('Usage data',S('settings.analytics.off'))]
Z=dict(title='Settings',active='settings',where='self-hosted')
pg('settings.branding.on','On',head('Settings')+tabs(SN,'Branding')+narrow(br(True)),**Z); pg('settings.branding.off','Off',head('Settings')+tabs(SN,'Branding')+narrow(br(False)),**Z)
pg('settings.branding.hosted','Hosted',head('Boxworks','You are the owner.')+tabs(OT,'Branding')+narrow(br(True)),**D)
pg('settings.branding.plan','Not in the plan (hosted)',head('Boxworks','You are the owner.')+tabs(OT,'Branding')+narrow(LIM('Taking the name off is not in your plan','Upgrade to show only your own name.','paint-brush'),br(True,'disabled')),**D)
REPORT='{\n  "version": "4.0.0",\n  "forms": 4,\n  "messages": 214,\n  "features": ["waitlists", "agents"]\n}'
LISTS='<div class="pair"><div><strong>What is sent, once a week</strong><ul class="plain"><li>The version of Formward</li><li>How many forms and messages there are</li><li>Which features are on</li></ul></div><div><strong>Never sent</strong><ul class="plain"><li>What is in a message</li><li>Names, email and IP addresses</li><li>The address of your server</li></ul><p class="muted">We see the internet address it comes from, as with every request, and don’t keep it.</p></div></div>'
def an(on,shown=False,says=''):
    last=('<hr class="hr">'+(f'<span class="field-key">last sent, December 15</span><pre class="code">{html.escape(REPORT)}</pre>' if shown else '')+(f'<p class="muted">{says}</p>' if says else '')) if on else ''
    return head('Settings')+tabs(SN,'Usage data')+narrow(card(toggle('Send usage data','Off unless you turn it on. It helps us see what people use.',on)+'<hr class="hr">'+LISTS+last,'Usage data'))
AGAIN=' It is tried again within a day.'
for n,l,a in (('off','Off',(False,)),('on','On',(True,True)),
    ('first','On, nothing sent yet',(True,False,'Nothing has been sent yet. The first one goes out within an hour.')),
    ('unsent','The first never left',(True,False,'The last one couldn’t be sent.'+AGAIN)),
    ('next','The next one never left',(True,True,'The one after it couldn’t be sent.'+AGAIN)),
    ('unknown','Nobody knows whether it arrived',(True,True,'We don’t know whether the last one arrived.'+AGAIN))):
    pg('settings.analytics.'+n,l,an(*a),**Z)
# backups
B=dict(title='Backups',active='backups',where='self-hosted'); 
get=card(facts(('File','formward.db'),('Size','508.6 KB'),('In it','4 forms, 214 messages, 2 waitlists'))+acts(btn('Download a copy','primary','download-simple'))+'<p class="form-hint" style="margin-top:10px">Safe while people are using it. Access tokens and sign-ins are left out. Keep the file private: the messages are in it.</p>','Your data')
W=note('This replaces everything here with the file. Everyone is signed out, you too, and every access token stops working.')
rs=lambda inner: card(W+inner,'Restore a copy')
dz=lambda t,s: f'<div class="dropzone" style="margin-top:10px">{ic("cloud-arrow-up")}<strong>{t}</strong><span class="dim">{s}</span></div>'
ob='<button class="btn btn-danger" disabled style="margin-top:10px">'+ic('arrow-u-up-left')+'Restore</button>'
BH=head('Backups')
pg('settings.backups.ready','Ready',BH+two(get,rs(dz('Drop a .db file here, or choose one','Up to 100 MB')+ob)),**B)
pg('settings.backups.picked','File picked',BH+two(get,rs(dz('formward-2026-12-14.db','496 KB')+acts(btn('Restore this copy','primary','arrow-u-up-left',S('settings.backups.confirm'))))),**B)
pg('settings.backups.confirm','Confirm',BH+two(get,rs(dz('formward-2026-12-14.db','496 KB')))+modal('Replace everything?','<p>What came in after December 14 is lost, unless you download a copy first. This can\'t be undone.</p>',btn('Replace everything','primary'),btn('Cancel',href=S('settings.backups.picked'))),**B)
pg('settings.backups.done','Restored',bare(done('Everything is back as it was on December 14.'),'<h4 style="margin-top:14px">Sign in</h4><p class="muted">Use the user name and password from that day.</p>',field('Username',inp()),field('Password',inp(t='password')),btn('Log in','primary',x='style="width:100%"')),layout='bare',title='Restored',where='self-hosted')
pg('settings.backups.refused','Refused',note('photos.zip is not a Formward copy. Nothing was changed.')+BH+two(get,rs(dz('Drop a .db file here, or choose one','Up to 100 MB')+ob)),**B)
pg('settings.backups.failed','Failed and put back',note('The restore failed, so we put your own data back. Nothing was changed.')+BH+two(get,rs(dz('Drop a .db file here, or choose one','Up to 100 MB')+ob)),**B)
def dg(n,rows,l,t): 
    b='<table role="presentation" width="100%" cellpadding="0" cellspacing="0">'+''.join(f'<tr class="r"><td class="v" style="padding-right:14px"><strong>{a}</strong><br><span class="q">{w}</span></td><td class="k" style="padding-right:0;text-align:right">{s}</td></tr>' for a,w,s in rows)+'</table>'
    page(4,'email.digest.'+n,l,email(t,'Look for a real one before they are deleted. Each waits 30 days.',('Open quarantine','#'),b,foot='You get this once a day, only when something was held.'),layout='raw')
H=[('Jane Doe','Contact: a pasted link','score 6'),('Casino Bonus','Contact: a link and a spam word','score 16'),('Best Price SEO','Quote request: three links','score 23')]
dg('few',H,'A few','3 messages were held today'); dg('many',H+[('Marketing Bot','Contact: two spam words','score 10'),('Crypto Pump','Open day: a spam word and a link','score 11')],'Many','128 messages were held today')
save(4)
