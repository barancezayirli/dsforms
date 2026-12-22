from kit import *
from mail import email
def pg(n,l,b,**k): page(5,n,l,b,**{**dict(title='Workshop places',active='waitlists'),**k})
ID='<span class="tag tag-neutral mono">/w/workshop</span>'
NW=btn('New waitlist','primary','plus',S('waitlist.new.empty'))
def wc(n,i,c,u): return card(f'<a class="wl" href="{S("waitlist.people.filled")}">{n}</a><div class="from-email mono">/w/{i}</div><div class="nums"><div><span>signups</span><b>{c}</b></div><div><span>unsubscribed</span><b>{u}</b></div></div>'+acts(btn('Signups','secondary','list-numbers',S('waitlist.people.filled')),btn('Settings','quiet','gear-six',S('waitlist.settings.saved'))))
pg('waitlist.list.filled','Filled',head('Waitlists','2 waitlists · 81 signups')+'<div class="grid">'+wc('Workshop places','workshop',54,3)+wc('Spring open day 2027','spring-open-day',27,0)+f'<a class="tile-new" href="{S("waitlist.new.empty")}">{ic("plus")}<strong style="font-weight:600">New waitlist</strong></a></div>',title='Waitlists',actions=NW)
pg('waitlist.list.none','None yet',empty('users-three','No waitlists yet','Collect email addresses before you launch. Each person gets a position, and you can write to all of them.',btn('Create a waitlist','primary','plus',S('waitlist.new.empty'))),title='Waitlists')
VAR='You can use {{name}}, {{email}} and {{position}}.'
def frm(n='',e='',s='You are number {{position}}',b='Hi {{name}},\n\nyou are number {{position}} on the list. We write when places open.\n\nAda, Boxworks'): return card(field('Name',inp(n,'Workshop places'),err=e)+field('Page after joining',inp(ph='https://yoursite.com/joined'),'Leave it empty for our own page.')), card(field('Subject',inp(s))+field('Text',area(b),VAR)+'<p class="form-hint">Leave the subject empty to send nothing.</p>','Confirmation email','Each new person gets it, with a link to leave the list.')
N=dict(title='New waitlist')
pg('waitlist.new.empty','Empty',head('New waitlist')+narrow(*frm(),acts(btn('Create waitlist','primary','plus'),btn('Cancel',href=S('waitlist.list.filled')))),**N)
pg('waitlist.new.errors','With an error',head('New waitlist')+narrow(*frm(e='Type a name.'),acts(btn('Create waitlist','primary','plus'),btn('Cancel'))),**N)
SN='<form method="POST" action="https://forms.example.com/w/workshop">\n  <input type="email" name="email" required>\n\n  <!-- people leave this empty, bots fill it -->\n  <input type="text" name="_honeypot" style="display:none" tabindex="-1">\n\n  <button type="submit">Join</button>\n</form>'
SB=btn('Signups','secondary','list-numbers',S('waitlist.people.filled'))
se=lambda t='',e='',v='Workshop places',m='': t+head('Workshop places',tag=ID)+two(stack(*frm(v,e),acts(btn('Save changes','primary','check',S('waitlist.settings.saved')))),stack(card(code(SN,'w'),'Put it on your site'),card(f'<div>{btn("Delete waitlist","danger","trash",S("waitlist.settings.delete"))}</div>','Delete this waitlist','Its 54 signups go with it.')))+m
pg('waitlist.settings.saved','Saved',se(done('Saved.')),actions=SB); pg('waitlist.settings.errors','With an error',se(e='Type a name.',v=''),actions=SB)
pg('waitlist.settings.delete','Delete: confirm',se(m=modal('Delete Workshop places?','<p>Its 54 signups and their positions are deleted. This can\'t be undone.</p>',btn('Delete waitlist','primary'),btn('Cancel',href=S('waitlist.settings.saved')))),actions=SB)
AX=btn('Export CSV','secondary','file-csv')+btn('Write to everyone','primary','megaphone',S('waitlist.write.empty'))
SG=btn('Settings','secondary','gear-six',S('waitlist.settings.saved'))
rm=f'<span style="display:block;text-align:right">{btn(ic("x"),"quiet",x="aria-label=Remove title=Remove")}</span>'
P0=[('Hannah Lee','hannah'),('Elif Demir','elif'),('Leon Fischer','leon'),('Ingrid Solberg','ingrid'),('Noah Berg','noah'),('Priya Nair','priya'),('Lucas Moreau','lucas')]
def ppl(un=()): return card(table(['Person','Position','Joined','',' '],[[who(n,e+'@example.com'),f'<strong>#{i+1}</strong>',f'Dec {4+i}, 1{i}:20',tag('unsubscribed') if i in un else '',rm] for i,(n,e) in enumerate(P0)]))
PH=head('Workshop places',tag=ID,right=SG)
pg('waitlist.people.none','None yet',PH+empty('list-numbers','Nobody yet','Put the form on your site, and people show here from number 1.',btn('Get the form','primary','code',S('waitlist.settings.saved'))),actions=AX)
pg('waitlist.people.filled','Filled',PH+stats(('Signups','54','in all'),('This week','12','new',1),('Unsubscribed','0','get no more emails'))+ppl(),actions=AX)
pg('waitlist.people.unsub','Some unsubscribed',PH+stats(('Signups','54','in all'),('This week','12','new',1),('Unsubscribed','3','get no more emails'))+ppl((1,4)),actions=AX)
sent=card(rows(f'<span><strong>Places open on Monday</strong><small>Dec 14, 51 of 51 sent</small></span><span class="end">{btn("Open","quiet",href=S("waitlist.sent.done"))}</span>',f'<span><strong>We picked a date</strong><small>Dec 2, 38 of 40 sent</small></span><span class="end">{btn("Open","quiet",href=S("waitlist.sent.failed"))}</span>'),'Sent before')
wr=lambda s='',b='',e='',top='',m='',dis=False: top+head('Write to everyone','Workshop places')+two(stack(card(field('Subject',inp(s),err=e)+field('Text',area(b,9),VAR)),acts(btn('Send to 51 people','primary','paper-plane-tilt',S('waitlist.write.confirm'),'aria-disabled=true' if dis else ''),'<span class="muted">3 people unsubscribed and get nothing.</span>')),sent)+m
X=('Places open on Monday','Hi {{name}},\n\nyou are number {{position}}. Places open on Monday at 9.\n\nAda, Boxworks')
W=dict(title='Write to everyone')
pg('waitlist.write.empty','Empty',wr(),**W); pg('waitlist.write.errors','With an error',wr('',X[1],'Type a subject.'),**W)
pg('waitlist.write.confirm','Confirm',wr(*X,m=modal('Send to 51 people?','<p><strong>Places open on Monday</strong> goes out now. You can\'t take it back.</p>',btn('Send','primary','paper-plane-tilt',S('waitlist.sent.sending')),btn('Cancel',href=S('waitlist.write.empty')))),**W)
pg('waitlist.write.plan','Email not in the plan (hosted)',head('Write to everyone','Workshop places')+f'<div class="limit">{ic("envelope-simple")}<div><strong>Email is not in your plan</strong><p>Upgrade to write to the 51 people on this list. You can still export them.</p></div>{btn("See plans","primary",href=S("plan.choose.upgrade"))}</div>',where='hosted',**W)
def sn(s,p,f,t,tg,x=''): return head('Places open on Monday',tag=tg)+stats(('Sent',s,f'of {t}'),('Waiting',p,'to go',1) if p!='0' else ('Waiting',p,'to go'),('Failed',f,'after 3 tries'))+f'<div class="bar" style="height:10px" role="img" aria-label="Progress"><i style="width:{round(int(s)*100/t)}%"></i></div>'+x+card('<div class="message">Hi {{name}},\n\nyou are number {{position}}. Places open on Monday at 9.\n\nAda, Boxworks</div>','What you wrote')
BK=dict(title='Workshop places',actions=btn('Back','secondary','caret-left',S('waitlist.write.empty')))
pg('waitlist.sent.sending','Sending',sn('32','19','0',51,tag('sending','blue'),'<p class="muted">You can leave this page. It goes on, also after a restart.</p>'),**BK)
pg('waitlist.sent.done','Sent',sn('51','0','0',51,tag('sent','neutral','check')),**BK)
pg('waitlist.sent.failed','Some failed',sn('38','0','2',40,tag('2 failed','outline','warning'),card(table(['Person','Why'],[['old@example.org','The address no longer exists'],['full@example.net','The mailbox is full']]),'Not sent')),**BK)
u=lambda n,l,b: page(5,'public.unsubscribe.'+n,l,b,title='Unsubscribe',layout='bare')
u('confirm','Confirm',bare(big('envelope-simple','Leave this list?','You get no more emails about <strong>Workshop places</strong> from Boxworks.'),btn('Leave the list','primary',href=P('public.unsubscribe.done'),x='style="width:100%"')))
u('done','Done',bare(big('check-circle','You have left the list','<strong>hannah@example.com</strong> gets no more emails about Workshop places.'),foot='Left by mistake? <a class="link" href="#">Join again</a>'))
u('invalid','Link not valid',bare(big('question','This link does not work','Open it again from the newest email. If it still fails, answer that email and ask to be taken off.')))
lv='You get this because you joined Workshop places at boxworks.example. <a href="#">Leave the list</a>'
page(5,'email.waitlist.confirm','Confirmation',email('You are number 54','',None,'<p style="white-space:pre-wrap">Hi Hannah,\n\nyou are number 54 on the list. We write when places open.\n\nAda, Boxworks</p>',brand=False,name='Boxworks',foot=lv+'<br>Made with Formward'),layout='raw')
page(5,'email.waitlist.broadcast','Broadcast',email('Places open on Monday','',None,'<p style="white-space:pre-wrap">Hi Hannah,\n\nyou are number 54. Places open on Monday at 9.\n\nAda, Boxworks</p>',brand=False,name='Boxworks',foot=lv+'<br>Made with Formward'),layout='raw')
save(5)
