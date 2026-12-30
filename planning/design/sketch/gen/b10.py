# Phase 6: the service's owner lets an agent in, and says yes to a deletion it prepared; what a
# customer hears when the service is stopped for them or its terms change. All names are made up.
from b2 import *
from kit import INDEX
INDEX.clear()
FULL='style="width:100%"'
def pg(n,l,b,**k): page(10,n,l,b,where='hosted',**{**dict(layout='bare'),**k})
CLOSE=lambda t: big('check-circle',*t)
# ---- the owner's agent asks to delete, a person decides
def ask(what,text,rows,go,keep='Keep it'):
    return bare(f'<h4>Delete {what}?</h4><p class="muted">{text}</p><div style="height:14px"></div>',facts(*rows),acts(btn(go,'danger','trash'),btn(keep,href=P('service.delete.kept'))),w=520,foot='This can\'t be undone. The question is open until December 31, 11:20.')
pg('service.delete.org','An organization',ask('Boxworks','Your agent asks for this. Nothing is deleted until you say so.',(('Owner','Ada Lind<br>ada@boxworks.example'),('Goes with it','2 forms and 157 messages<br>2 waitlists and 81 people<br>Access for 3 members'),('Plan','Free'),('Reason','They asked for it by email'),('Asked','December 30, 11:20')),'Delete everything'),title='Delete an organization')
pg('service.delete.account','An account',ask('the account of Ada Lind','Your agent asks for this. Nothing is deleted until you say so.',(('Email','ada@boxworks.example'),('Leaves','North Studio, as a member'),('Reason','They asked for it by email'),('Asked','December 30, 11:20')),'Delete the account'),title='Delete an account')
pg('service.delete.paid','It still pays',bare(big('credit-card','Cancel the plan first','Boxworks pays for a plan until December 31. Cancel it in Stripe, then open this page again.'),btn('Back',x=FULL)),title='Delete an organization')
pg('service.delete.done','Deleted',bare(CLOSE(('Boxworks is deleted','Its forms no longer accept messages. You can close this page.'))),title='Deleted')
pg('service.delete.kept','Kept',bare(CLOSE(('Nothing was deleted','Boxworks stays as it is. You can close this page.'))),title='Kept')
pg('service.delete.old','Too old, or answered already',bare(big('hourglass-medium','This question is closed','It was answered already, or it is older than a day. Ask your agent to prepare it again.')),title='Closed')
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
# ---- the postal address that stands in every email to a waitlist
def wr(v='',e=''): return head('Write to everyone','Early access')+narrow(card(field('Subject',inp('Places open on Monday'))+field('Text',area('Hello, the first places open on Monday at nine.',5))),card(field('Postal address',area(v,3),'' if e else 'A PO box is fine. We keep it for the next time.',e),'Where can people write to you?','It stands at the end of every email to a waitlist, next to the link to leave it. The law asks for it.'),acts(btn('Send to 51 people','primary','paper-plane-tilt'),btn('Cancel')))
pg('waitlist.write.address','The first time',wr(),layout='app',title='Early access',active='waitlists')
pg('waitlist.write.address.errors','Left empty',wr(e='Type the address people can write to.'),layout='app',title='Early access',active='waitlists')
save(10)
