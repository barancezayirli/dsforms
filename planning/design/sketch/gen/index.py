from kit import *
import glob,re
N={1:'Daily use',2:'Accounts, organizations and paying',3:'Setting up a form',4:'Settings and agents',5:'Waitlists',6:'The website',7:'Small states of organizations and limits',8:'Extras and the payment itself',9:'Tags and agents',10:'Running the service'}
A='http://127.0.0.1:18093'; H='http://127.0.0.1:18094'
one=[('Home','/admin?range=30',A),('Messages of a form','/admin/forms/quote-request',A),('Quarantine, now with the message','/admin/quarantine',A),('Filter rules','/admin/rules',A),('Forms','/admin/forms',A),('Search','/admin/search?q=boxes',A),('Sign in','/admin/login',A),('Hosted: forms and the organization menu','/admin/forms',H)]
b=head('All screens','Every screen and state, drawn with sample data. Nothing is really sent or saved.')
def grp(t,rs): return card('<div class="scr">'+''.join(f'<div class="scr-r"><strong>{n}</strong><span>{l}</span></div>' for n,l in rs)+'</div>',t)
L=lambda t,u: f'<a class="chip" href="{u}">{t}</a>'
b+=grp('1. '+N[1],[('Screens',''.join(L(t,h+u) for t,u,h in one))])
for f in sorted(glob.glob('gen/index*.json'),key=lambda f:int(re.sub(r'\D','',f))):
    d={}; 
    for bt,n,l,lay,w in json.load(open(f)):
        k='.'.join(n.split('.')[:-1]); d.setdefault((k,w if bt==2 else ''),[]).append(L(l+(' · hosted' if w=='hosted' and bt!=2 else ''),(H if w=='hosted' else A)+('/p/' if lay!='app' else '/admin/s/')+n))
    b+=grp(f'{bt}. {N[bt]}',[(k[0],''.join(v)) for k,v in d.items()])
page(0,'all','All',f'<div class="stack">{b}</div>',title='All screens',active='all',crumb='Design')
