# Phase 3, paying: what batch 2 left out or drew otherwise. Plans, extras and prices come from Stripe, and a card is
# typed on Stripe's page only. Every name, price and number here is made up.
from b2 import *
from kit import INDEX
INDEX.clear()
def pg(n,l,b,**k): page(8,n,l,b,where='hosted',**k)
Z='$00.00'
PZ=f'<div class="price">{Z}<small>a month</small></div>'
MAIL='Emails about new messages, and emails to your waitlists.'
def extra(b,t='',s=''): return f'{ic("envelope-simple")}<span><strong>Email</strong> {t}<small>{s or MAIL}</small></span><span class="end">{b}</span>'
XC=lambda *r: card(rows(*r),'Extras','Added to any plan. Add or stop one at any time.')
OFF=extra(btn('Add','secondary',href=S('plan.extra.add')),s=f'{MAIL} 5,000 emails for {Z} a month.')
ON=extra(btn('Stop','secondary',href=S('plan.extra.stop')),tag('on','blue'),f'5,000 emails for {Z} a month.')
base=[usage('Submissions this month',1042,10000),usage('Forms',5,20),usage('Users',3,10)]
SEC=INC('20 forms','10 users','10,000 submissions a month')+acts(btn('Change plan','primary',href=S('plan.choose.three')),btn('Payment and invoices',href=S('plan.billing.extra')))
def mine(sub,uses,x,top='',name='Second plan',inc=SEC): return head('Plan',sub)+top+two(stack(card(''.join(uses),'What you use','Counts start again on January 1.'),XC(x)),card(inc,name))
NEXT='Next payment on January 1, 2027.'
# ---- the extra
pg('plan.extra.off','The plan page, email not added',mine(NEXT,base,OFF),**D)
pg('plan.extra.on','Email added',mine(NEXT,base+[usage('Emails this month',1240,5000)],ON),**D)
pg('plan.extra.add','Add email',head('Add email')+narrow(card(facts(('Extra','Email, 5,000 a month'),('Every month',f'{Z}, tax included'),('Today',f'{Z}, for the days left this month'),('Next payment','January 1, 2027'),('Card','Visa ending in 4242'))),acts(btn(f'Add and pay {Z}','primary',href=S('plan.extra.added')),btn('Cancel',href=S('plan.extra.off')))),**D)
pg('plan.extra.added','Just added',mine(NEXT,base+[usage('Emails this month',0,5000)],ON,done('Email is on. New messages are sent to the address of each form.')),**D)
pg('plan.extra.stop','Stop email',mine(NEXT,base+[usage('Emails this month',1240,5000)],ON)+modal('Stop email?','<p>It works until December 31, which is paid. After that no emails go out about new messages or to your waitlists. Messages still arrive in the inbox.</p>',btn('Stop on December 31','primary',href=S('plan.extra.ending')),btn('Keep email')),**D)
pg('plan.extra.ending','Stopped, running to its end',mine(NEXT,base+[usage('Emails this month',1240,5000)],extra(btn('Keep it','secondary',href=S('plan.extra.on')),tag('until December 31'),f'5,000 emails for {Z} a month.')),**D)
pg('plan.extra.over','The emails of the month are used',mine(NEXT,base+[usage('Emails this month',5000,5000,full=True)],ON,note('The 5,000 emails of December are used. New messages still arrive in the inbox. Emails start again on January 1.','envelope-simple')),**D)
# ---- where email is missing
pg('form.notify.extra','A form, email not added',head('Quote request','133 submissions')+LIM('No emails are sent about new messages','Add email to your plan, and each new message is sent to the address below.','Add email','envelope-simple')+narrow(card(field('Name',inp('Quote request'))+field('Notify address',inp('ada@boxworks.example'))+acts(btn('Save changes','primary')),'Form')),title='Quote request',active='forms')
# ---- choosing and paying
def three(cur,b): return '<div class="plans">'+''.join(col(n,p,i,b[k],cur==k) for k,(n,p,i) in enumerate([('Free','<div class="price">$0</div>',['5 forms','3 users','1,000 submissions a month']),('Second plan',PZ,['20 forms','10 users','10,000 submissions a month']),('Third plan',PZ,['50 forms','30 users','50,000 submissions a month'])]))+'</div>'
UP=lambda: btn('Upgrade','primary',href=S('plan.pay.first'))
pg('plan.choose.three','Choose, with the extras under it',head('Choose a plan','Change it at any time.')+three(0,[nb,UP(),UP()])+XC(OFF),**D)
pg('plan.pay.first','The first payment',head('Upgrade to the second plan')+narrow(card(facts(('Plan','Second plan'),('Every month',f'{Z}, tax included'),('Today',f'{Z}, for the days left this month'),('Next payment','January 1, 2027'))+'<hr class="hr">'+check('Email, 5,000 a month',f'{MAIL} {Z} a month, {Z} today.')+'<p class="muted" style="margin-top:14px">You type your card on the page of Stripe, our payment service. The receipt comes from Link, a part of Stripe, which sells Formward for us.</p>'),acts(btn('Go on to payment','primary',href=S('plan.pay.waits')),btn('Cancel',href=S('plan.choose.three')))),**D)
pg('plan.pay.change','A later change, with the card known',head('Upgrade to the third plan')+narrow(card(facts(('Plan','Third plan'),('Every month',f'{Z}, tax included'),('Today',f'{Z}, for the days left this month'),('Next payment','January 1, 2027'),('Card','Visa ending in 4242'))),acts(btn(f'Upgrade and pay {Z}','primary',href=S('plan.choose.done')),btn('Cancel',href=S('plan.choose.three')))),**D)
pg('plan.pay.down','To a smaller plan that fits',head('Go down to the second plan')+narrow(card(facts(('Now','Third plan, until December 31'),('From January 1',f'Second plan, {Z} every month, tax included'))+'<p class="muted" style="margin-top:14px">Nothing is paid today, and nothing is deleted.</p>'),acts(btn('Go down on January 1','primary'),btn('Keep my plan',href=S('plan.extra.on')))),**D)
pg('plan.pay.waits','Back from the payment, before it is confirmed',mine('Boxworks is on the Free plan.',[usage('Submissions this month',1000,1000,txt='1,042 of 1,000',full=True),usage('Forms',5,5),usage('Users',3,3)],OFF,note('Your payment is being confirmed. It usually takes a few seconds, and you can leave this page.','hourglass-medium'),'Free',INC('5 forms','3 users','1,000 submissions a month')),**D)
pg('plan.pay.nothing','Back without paying',head('Choose a plan','Change it at any time.')+note('Nothing was paid, and nothing changed.','receipt')+three(0,[nb,UP(),UP()])+XC(OFF),**D)
pg('plan.pay.closed','Stripe does not answer',head('Upgrade to the second plan')+narrow(note('The payment page does not open right now. Nothing was paid. Try again in a few minutes.'),card(facts(('Plan','Second plan'),('Every month',f'{Z}, tax included'))),acts(btn('Try again','primary'),btn('Cancel',href=S('plan.choose.three')))),**D)
# ---- payment and invoices
iv=[[d,Z,tag(t),f'<span style="display:block;text-align:right">{btn("PDF","quiet","download-simple")}</span>'] for d,t in(('December 1, 2026','paid'),('November 1, 2026','paid'),('October 1, 2026','paid back'))]
pg('plan.billing.extra','Paying, with an extra',head('Payment and invoices',f'Second plan and email, {Z} every month.')+two(IT(iv),stack(card(facts(('Card','Visa ending in 4242'),('Next payment','January 1, 2027'),('Receipts to','hello@boxworks.example'))+acts(btn('Change on the payment page','secondary','credit-card')),'Payment'),card(f'<div>{btn("Cancel the plan","danger")}</div>','Cancel','You keep the plan and its extras until December 31.'))),**D)
pg('plan.failed.pay','A payment that failed, without a card field',head('Fix your payment','The bank said no to Visa ending in 4242 on December 1.')+two(card(facts(('Open',Z),('Card','Visa ending in 4242'))+acts(btn('Pay with another card','primary'),btn('Try this card again'))),card('<ol class="when"><li><strong>December 1</strong>The payment failed. Everything still works.</li><li><strong>December 8</strong>We try again.</li><li><strong>December 15</strong>Boxworks goes to the Free plan and email stops. Nothing is deleted.</li></ol>','What happens next')),**D)
pg('plan.usage.admin','What an admin sees',head('Plan','Boxworks is on the second plan.')+two(card(''.join(base+[usage('Emails this month',1240,5000)]),'What you use','Counts start again on January 1.'),card(INC('20 forms','10 users','10,000 submissions a month','5,000 emails a month')+'<p class="muted" style="margin-top:14px"><strong>Ada Lind</strong>, the owner, can change the plan.</p>','Second plan')),**D)
save(8)
