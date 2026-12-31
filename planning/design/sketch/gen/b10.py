# Phase 6: the service's owner lets an agent in, and says yes to a deletion it prepared; what a
# customer hears when the service is stopped for them or its terms change. All names are made up.
from b2 import *
from kit import INDEX
INDEX.clear()
FULL='style="width:100%"'
def pg(n,l,b,**k): page(10,n,l,b,where='hosted',**{**dict(layout='bare'),**k})
CLOSE=lambda t: big('check-circle',*t)
# ---- the owner's agent asks to delete, a person decides
ASKS='Your agent asks for this. Nothing is deleted until you say so.'
NOTICE='<div style="height:14px"></div><p class="muted">Our terms promise its owners at least 14 days\' notice, unless the law forbids it or others would be harmed. Write to them first.</p><div style="height:6px"></div>'
def ask(what,rows,go,more='',p='',e=''):
    return bare((note(e) if e else '')+f'<h4>Delete {what}?</h4><p class="muted">{ASKS}</p><div style="height:14px"></div>',facts(*rows),more,field('Your password',inp(t='password'),err=p),acts(btn(go,'danger','trash'),btn('Keep it',href=P('service.delete.kept'))),w=520,foot='This can\'t be undone. The question is open until December 31, 11:20.')
WHY=(('Reason','They asked for it by email.'),('Asked','December 30, 11:20'))
GOES='2 forms and 157 messages<br>2 waitlists and 81 people on them<br>Access for 3 members'
OPEN=(('Owners','ada@boxworks.example<br>sales@boxworks.example'),('Goes with it',GOES),('Plan','Free'),('Suspended','No'))+WHY
ACCOUNT=(('Email','ada@boxworks.example'),('Leaves','North Studio, as a member'))+WHY
def org(rows=OPEN,**k): return ask('Boxworks',rows,'Delete everything',NOTICE,**k)
def person(**k): return ask('the account of ada@boxworks.example',ACCOUNT,'Delete the account',**k)
pg('service.delete.org','An organization',org(),title='Delete an organization')
pg('service.delete.suspended','Suspended, with a plan that is paid',org((('Owner','ada@boxworks.example'),('Goes with it',GOES),('Plan','Plus<br>The rest of the month they paid for is not paid back.'),('Suspended','Since December 14'))+WHY),title='Delete an organization')
pg('service.delete.errors','A wrong password',org(p='This is not your current password.'),title='Delete an organization')
pg('service.delete.locked','Too many wrong passwords',org(e='Too many failed attempts. Try again in 15 minutes.'),title='Delete an organization')
pg('service.delete.changed','The reason changed while the page was open',org(e='The reason was changed while this page was open. Read it again before you decide.'),title='Delete an organization')
pg('service.delete.account','An account',person(),title='Delete an account')
pg('service.delete.paid','It still pays',bare(big('credit-card','Cancel the plan first','Boxworks pays for a plan until December 31. Cancel it in Stripe, then open this page again.'),btn('Back',x=FULL)),title='Delete an organization')
pg('service.delete.owner','The account is the only owner of an organization',bare(big('users','Boxworks needs an owner first','ada@boxworks.example is its only owner. Somebody else has to become an owner, or the organization is deleted first.'),btn('Back',x=FULL)),title='Delete an account')
pg('service.delete.runs','The account runs the service by now',bare(big('users','This account runs the service','It is never deleted this way.'),btn('Back',x=FULL)),title='Delete an account')
pg('service.delete.done','Deleted',bare(CLOSE(('Boxworks is deleted','Its forms no longer accept messages. You can close this page.'))),title='Deleted')
pg('service.delete.done.account','An account is deleted',bare(CLOSE(('The account of ada@boxworks.example is deleted','You can close this page.'))),title='Deleted')
pg('service.delete.kept','Kept',bare(CLOSE(('Nothing was deleted','Boxworks stays as it is. You can close this page.'))),title='Kept')
pg('service.delete.old','Too old, and nobody answered',bare(big('hourglass-medium','This question is closed','It was answered already, or it is older than a day. Ask your agent to prepare it again.')),title='Closed')
pg('service.delete.old.no','Answered with a no already',bare(big('hourglass-medium','This question is closed','Nothing was deleted. Ask your agent to prepare it again.')),title='Closed')
pg('service.delete.old.yes','Answered with a yes already',bare(big('hourglass-medium','This question is closed','It was deleted.')),title='Closed')
pg('service.delete.gone','It is gone already',bare(CLOSE(('There is nothing left to delete','It is not there any more. You can close this page.'))),title='Closed')
# ---- letting the agent in
CAN=''.join(check(*x) for x in (('Look things up','Organizations, accounts, plans, usage and how the service is doing. Never what is in a message.',True),('Stop and start','Suspend an organization and restore it, and give it other limits until a day.',True),('Ask to delete','It prepares a deletion. You say yes or no on a page of your own.',False)))
def approve(e='',p=''): return bare('<h4>Let <strong>Claude</strong> run the service?</h4><p>It acts as <strong>you</strong>, for all organizations. Everything it does is written down.</p>',(note(e) if e else '')+CAN,field('Your password',inp(t='password'),err=p),acts(btn('Allow','primary'),btn('Don\'t allow')),w=520,foot='You can disconnect it at any time on your account page.')
pg('service.approve','Let the agent in',approve(),title='Let an app in')
pg('service.approve.errors','Nothing ticked, and a wrong password',approve('Pick at least one thing it may do.','This is not your current password.'),title='Let an app in')
# ---- the customer's side
pg('terms.changed','The terms have changed',bare('<h4>Our terms have changed</h4><p class="muted">They hold from January 15. In short:</p><ul class="plain"><li>Formward is run by a company now</li><li>Your plan, your price and your data stay as they are</li></ul>',check('I accept the new <a class="link" href="/p/web.legal.terms">terms</a>'),btn('Go on','primary',x=FULL+' '),foot='You don\'t agree? <a class="link" href="#">Export everything</a> or <a class="link" href="#">delete your account</a>.',w=430),title='New terms')
def em(n,l,*a,**k): page(10,'email.service.'+n,l,email(*a,**k),layout='raw',where='hosted')
em('suspended','An organization is suspended','Boxworks is suspended','Its forms don\'t accept messages for now. Nothing is deleted.',body='<div class="m">One of your forms was used to send a false bank page.</div>',after='You think this is a mistake? Answer this email. You can still sign in and export everything.')
em('restored','It is open again','Boxworks is open again','Its forms accept messages again. Everything is as it was before.',('Open Boxworks','#'))
em('agent','An agent was let in','An agent was let in','“Claude” can run the service from now on, as you. This is what it may do:',('Open your account','#'),body='<ul class="plain"><li>Look things up</li><li>Stop and start</li></ul>',after='It was not you? Disconnect it on your account page, and choose a new password.')
em('deleted','It was deleted by us','Boxworks is deleted','We deleted its forms, messages, waitlists and members on December 30.',body='<div class="m">You asked us to, by email.</div>',after='You did not ask for this? Answer this email.')
em('deleted.account','An account was deleted by us','Your account is deleted','We deleted it on December 30.',body='<div class="m">You asked us to, by email.</div>',after='You did not ask for this? Answer this email.')
# ---- the postal address that stands in every email to a waitlist
def wr(v='',e=''): return head('Write to everyone','Early access')+narrow(card(field('Subject',inp('Places open on Monday'))+field('Text',area('Hello, the first places open on Monday at nine.',5))),card(field('Postal address',area(v,3),'' if e else 'A PO box is fine. We keep it for the next time.',e),'Where can people write to you?','It stands at the end of every email to a waitlist, next to the link to leave it. The law asks for it.'),acts(btn('Send to 51 people','primary','paper-plane-tilt'),btn('Cancel')))
pg('waitlist.write.address','The first time',wr(),layout='app',title='Early access',active='waitlists')
pg('waitlist.write.address.errors','Left empty',wr(e='Type the address people can write to.'),layout='app',title='Early access',active='waitlists')
save(10)
