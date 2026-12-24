# The small states of phase 2 that batch 2 left out (spec D18). They use the parts and the people of b2.py.
from b2 import *
from kit import INDEX
INDEX.clear()
def pg(n,l,b,**k): page(7,n,l,b,where='hosted',**k)
FULL='style="width:100%"'
ASK=lambda t,p,i='users': LIM(t,p,'Ask us for more',i)
# ---- not allowed
pg('role.no.page','A page your role does not open',empty('lock-key','This page is for owners and admins','You are a member of Boxworks: you read messages and mark them. <strong>Ada Lind</strong> and <strong>Omar Haddad</strong> can change your role.',btn('Back to Home',href='/admin?range=30')),title='Members',active='')
pg('role.no.action','An action, after the role changed',note('Nothing was deleted. You are a member of Boxworks now, and only owners and admins delete messages.')+head('Quote request','133 submissions')+empty('tray','The rest of the page','The sentence stands above the page you were on.'),title='Quote request',active='forms')
# ---- a link from an email is confirmed with a button
pg('confirm.link.signup','Email of a new account',bare(big('envelope-open','Confirm your email','You create an account for <strong>ada@boxworks.example</strong>.'),btn('Confirm','primary',href=P('auth.verify.done'),x=FULL),foot='It was not you? Then close this page.'),title='Confirm your email',**A)
pg('confirm.link.address','A new address',bare(big('envelope-open','Use this address from now on?','You sign in with <strong>ada@lind.example</strong> instead of <strong>ada@boxworks.example</strong>. Your password stays the same.'),btn('Use the new address','primary',x=FULL),foot='You did not ask for this? Then close this page.'),title='New address',**A)
# ---- an invite to a full organization
pg('org.accept.full','The organization is full',bare(big('users-three','Boxworks has no free place','All its places for people are taken. Ask <strong>Ada Lind</strong>, who invited you. Your invite works until December 29, so you can come back to this link.')),title='Join Boxworks',**A)
# ---- leaving
LV=card(acts(btn('Leave Boxworks','danger','sign-out')),'Leave','You lose access to its messages at once. Your tokens and connected apps for it end.')
pg('org.leave.admin','The question, as an admin',head('Boxworks','You are an admin.')+tabs(OT[:3],'General')+narrow(card(field('Name',inp('Boxworks'))+acts(btn('Save changes','primary'))),LV)+modal('Leave Boxworks?','<p>You lose access at once, and your tokens and connected apps for it end. Invites you sent that still wait end too. Its forms and messages stay.</p>',btn('Leave','primary'),btn('Stay')),title='Organization',active='org')
pg('org.leave.owner','As the only owner',head('Boxworks','You are the owner.')+tabs(OT,'General')+narrow(card(field('Name',inp('Boxworks'))+acts(btn('Save changes','primary'))),card('<p class="muted">You are the only owner. To leave, make someone else an owner first.</p>'+acts(btn('Open members',href=S('org.members.several'))),'Leave')),title='Organization',active='org')
pg('org.leave.done','After leaving',done('You left Boxworks.')+head('North Studio','2 forms')+empty('tray','The rest of the page','You land in your other organization. With no other one, you are asked to name a new one.'),title='Home',active='')
# ---- messages and sign-ups that wait
pg('limit.waiting.waitlist','Sign-ups that wait',head('Early access','Waitlist')+stats(('Joined','412','all time'),('This week','18','new people',1),('Waiting','7','over the limit'))+ASK('7 sign-ups are waiting','Boxworks used its 1,000 submissions of December. The 7 people got their place in line. You see them, and they get their email, when there is more room. The first is deleted on January 18.','clock')+empty('users','The rest of the page','The people who joined, as today.'),title='Early access',active='waitlists')
hf=lambda t: head('Quarantine','37 held')+t+empty('shield-check','The rest of the page','The list and the message, as today.')
pg('limit.release.one','"Not spam" when the month is full',hf(ASK('This message waits for room','It is not spam any more. But Boxworks used its 1,000 submissions of December, so it is kept until January 22 and moves to the inbox when there is more room.','clock')),title='Quarantine',active='quarantine')
pg('limit.release.many','"Not spam" on 40, with room for 3',hf(ASK('3 messages moved to the inbox, 37 wait for room','The 3 oldest took the last places of December. The others are kept until January 22.','clock')),title='Quarantine',active='quarantine')
pg('limit.release.hidden','A held message over the allowance',head('Quarantine','1,204 held')+two(card(facts(('Score','9 of 5'),('Reasons','Too many links: 4 points<br>Your rule: 5 points'),('Came on','December 20, 14:02'))+'<p class="muted" style="margin-top:12px">Boxworks held 1,000 messages in December. Later ones are kept for 14 days, but only their score is shown.</p>','Text and sender are hidden'),card(acts(btn('Not spam','primary'),btn('Delete')),'Decide')),title='Quarantine',active='quarantine')
# ---- emails about new messages go to an address outside of the organization only after its yes
NT=lambda x,h='': head('Quote request','133 submissions')+h+narrow(card(field('Name',inp('Quote request'))+field('Notify address',inp('sales@lind.example'))+x+acts(btn('Save changes','primary')),'Form'))
pg('form.notify.waits','An address that has not said yes yet',NT(note('<strong>sales@lind.example gets no emails yet.</strong> We sent a link there. Once somebody says yes, new messages go there too. Until then they are only in the inbox.','envelope-open',btn('Send the link again','ghost'))),title='Quote request',active='forms')
pg('confirm.link.notify','Emails about new messages',bare(big('envelope-open','Get the new messages of Boxworks?','Boxworks wants to send every new message of its forms to <strong>sales@lind.example</strong>.'),btn('Yes, send them here','primary',x=FULL),foot='You don\'t know Boxworks? Then close this page.'),title='New messages',**A)
pg('confirm.link.notify.done','After the yes',bare(big('check-circle','You get the new messages of Boxworks','They come to <strong>sales@lind.example</strong> from now on.')),title='New messages',**A)
# ---- emails
def em(n,l,*a,**k): page(7,'email.new.'+n,l,email(*a,**k),layout='raw',where='hosted')
em('address','Confirm a new address','Confirm your new address','You asked to sign in to Formward with ada@lind.example. The link works for 24 hours.',('Confirm this address','#'),after='You did not ask for this? Then do nothing, and nothing changes.')
em('moved','To the old address','Your address was changed','You sign in with ada@lind.example from now on. This is the last email to ada@boxworks.example.',after='It was not you? Then write to hello@formward.example at once.')
em('exists','You have an account already','You have an account already','Someone tried to use ada@boxworks.example for an account. You have one already, so nothing changed.',('Sign in','#'),after='You forgot your password? Choose "Forgot your password?" on that page. It was not you? Then do nothing.')
em('notify','Emails about new messages','New messages of “Boxworks”','“Boxworks” wants to send every new message of its forms to sales@lind.example. Open this link to say yes. It works for 7 days.',('See and confirm','#'),after='You don\'t know “Boxworks”? Then do nothing, and no messages come.')
save(7)
