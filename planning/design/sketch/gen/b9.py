# Phase 5, tags and agents: a step that an agent prepared and a person turns on, and a step that
# runs only for a tag. Every name, address and number here is made up.
from b3 import *
from kit import INDEX
INDEX.clear()
def pg(n,l,b,**k): page(9,n,l,b,**{**dict(title='Quote request',active='forms'),**k})
def st(n,l,on,*b,**k): pg(n,l,head('Quote request',tag=ID)+tabs(FT,on)+''.join(b),actions=SUB,**k)
ALL=btn('All actions','secondary','caret-left',S('form.actions.waiting'))
def waits(end): return f'<li class="step off"><span class="step-i">{ic("webhooks-logo")}</span><a class="step-t" href="{S("form.action.waiting")}"><strong>Send to a webhook</strong><small>https://hooks.example.net/orders</small><span style="display:block;margin-top:5px">{tag("waits for you","blue")}</span></a><span class="end">{end}</span></li>'
TOP=lambda t,a='': note(t,'robot',a)
# the list of steps
st('form.actions.waiting','An action waits for you','After a submit',TOP('An agent added an action that sends messages to a new place. Nothing goes there until you turn it on.'),flow(mail,tw(),waits(btn('Look at it','secondary',href=S('form.action.waiting'))),pgx))
# the step itself
WHO=facts(('Goes to','<strong>https://hooks.example.net/orders</strong>'),('What is sent','Every new message, with all its fields'),('Added by','Form builder, an agent of admin'),('When','Dec 29, 11:20'))
GAP='<div style="height:14px"></div>'
def one(b,*a): return head('Send to a webhook')+narrow(card(b),*a)
pg('form.action.waiting','Turn it on or not',one(TOP('Do you know this address? Whoever owns it gets every new message.')+GAP+WHO,acts(btn('Turn it on','primary','check',S('form.action.turnedon')),btn('Remove','quiet',href=S('form.actions.several')))),actions=ALL)
pg('form.action.waiting.no','Somebody who may not turn it on',one(TOP('Nothing goes there yet. An owner or an admin of your organization can turn it on.')+GAP+WHO),actions=ALL,where='hosted')
on=step('webhooks-logo','Send to a webhook','https://hooks.example.net/orders')
st('form.action.turnedon','Turned on','After a submit',done('It is on. New messages go to hooks.example.net from now on.'),flow(mail,tw(),on,pgx))
# only for a tag
def only(v,hint,err=''): return '<hr class="hr"><div class="field"><span>Run it for</span>'+check('Every message','',False,'radio','w')+check('Only messages with a tag','It runs when the tag is added.',True,'radio','w')+'</div>'+field('Tag',inp(v,'sales lead'),hint,err)
def tagged(o): return head('Save the person in Twenty')+narrow(card(CON('Twenty','Connected','user-plus','connect.twenty.on')+MAP(('name','Name'),('email','Email'),('company','Company'),('message','Note'))+o),acts(btn('Save action','primary','check',S('form.actions.several')),btn('Send a test','secondary','paper-plane-tilt'),btn('Remove','quiet')))
pg('form.action.tag','Only for a tag',tagged(only('sales lead','Used on this form: sales lead, support, big order.')),actions=ALL)
pg('form.action.tag.errors','No tag typed',tagged(only('','','Type a tag, or choose "Every message".')),actions=ALL)
save(9)
