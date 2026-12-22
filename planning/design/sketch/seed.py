import subprocess,urllib.request,urllib.parse,sqlite3,random,time,sys,datetime as D,json
B=sys.argv[1]; db=sqlite3.connect(sys.argv[2],timeout=10); random.seed(7)
forms=[('quote-request','Quote request','sales@example.com'),('contact','Contact','hello@example.com'),('open-day','Open day','events@example.com'),('price-list','Price list','sales@example.com')]
for i,n,e in forms: db.execute("INSERT INTO forms(id,name) VALUES(?,?)",(i,n))
wl=[('spring-boxes','Spring box collection',58),('workshop','Workshop places',23)]
for i,n,_ in wl: db.execute("INSERT INTO waitlists(id,name) VALUES(?,?)",(i,n))
db.commit()
def post(p,d,ip):
    r=urllib.request.Request(B+p,urllib.parse.urlencode(d).encode(),{'Accept':'application/json','X-Forwarded-For':ip})
    try: return urllib.request.urlopen(r).status
    except urllib.error.HTTPError as e: return (e.code,e.read()[:120])
N=['Mehmet Yılmaz','Jane Doe','Amara Osei','Tomás Rivera','Claire Dubois','Leon Fischer','Ingrid Solberg','Hannah Lee','Priya Nair','Kenji Watanabe','Ada Lind','Omar Haddad','Sofia Marin','Noah Berg','Elif Demir','Lucas Moreau','Mina Park','Jonas Weber']
MS={'quote-request':['We need about 400 printed boxes by the end of March. Can you send a price for two sizes, and is delivery to Izmir included?','2,000 labels for hot sauce bottles, please. The bottles are 5 cm wide.','Tea boxes with a small window, about 1,000. How long does printing take?','Soap labels in three colours. Could we start with 200 of each?','Paper bags with our logo, 5,000 a month from April.'],'contact':['Do you also make small orders for shops, fewer than 50 pieces?','We bake 900 loaves a day and need paper bags. Who should we talk to?','Is your workshop open on Saturdays?','My last order arrived with one damaged box. Can you replace it?'],'open-day':['I would like to bring two colleagues with me. Is that all right?','Is there parking near the workshop?','Will you show how the printing works?'],'price-list':['Which sizes do you keep in stock?','Please send me the prices for 2027.']}
W=[92,64,41,17]; bad=0
order=[f[0] for f,w in zip(forms,W) for _ in range(w)]; random.shuffle(order)
order[-3:]=['open-day','contact','quote-request']
for k,f in enumerate(order):
    n={len(order)-1:N[0],len(order)-2:N[1],len(order)-3:N[2]}.get(k,random.choice(N)); mail=n.split()[0].lower().replace('á','a').replace('ı','i')+'@example.'+('net' if len(n)%2 else 'com')
    d={'name':n,'email':mail,'message':MS[f][0] if k>=len(order)-3 else random.choice(MS[f])}
    if f=='quote-request': d.update(company=n.split()[-1]+' '+('Ambalaj' if n==N[0] else 'Foods'),quantity='400' if k==len(order)-1 else random.choice(['200','1,000','2,000']))
    s=post('/f/'+f,d,f'203.0.113.{10+k}'); bad+=s!=200
    if s!=200 and bad<4: print(f,s)
sp=[('Casino Bonus','win@promo.example','Best casino bonus! [url=http://spin.example]click here[/url] http://spin.example/a http://spin.example/b http://spin.example/c'),('http://cheap.example','seo@cheap.example','Buy backlinks now, guaranteed first page. <a href="http://cheap.example">Order</a>'),('xkqzvbnm','q@mail.example','hjkqwrtpzxcv bnmqwrtzx <a href="http://a.example">x</a>'),('Crypto Desk','desk@coin.example','Double your bitcoin investment today <a href="http://coin.example">start</a> http://coin.example/2'),('SEO Team','team@rank.example','We can improve your SEO ranking. Visit http://rank.example http://rank.example/2 http://rank.example/3 http://rank.example/4'),('Pharma','sale@pills.example','cheap viagra [url=http://pills.example]buy[/url]')]
for j in range(26):
    n,e,m=sp[j%6]; post('/f/'+forms[j%3][0],{'name':n,'email':e,'message':m},f'198.51.100.{20+j%6*9}')
time.sleep(1)
now=D.datetime.now(D.timezone.utc).replace(tzinfo=None); fmt=lambda t:t.strftime('%Y-%m-%d %H:%M:%S')
print('sample stored time',db.execute("select created_at,typeof(created_at) from submissions limit 1").fetchone())
ok=[r[0] for r in db.execute("select id from submissions where is_held=0 order by rowid")]; held=[r[0] for r in db.execute("select id from submissions where is_held=1 order by rowid")]
print('ok',len(ok),'held',len(held),'errors',bad)
tm=[]
while len(tm)<len(ok)-3:
    t=now-D.timedelta(days=random.random()*29+.6)
    if t.weekday()<5 or random.random()<.35: tm.append(t)
tm=sorted(tm)+[now-D.timedelta(hours=21),now-D.timedelta(hours=2,minutes=4),now-D.timedelta(minutes=40)]
for k,(i,t) in enumerate(zip(ok,tm)): db.execute("update submissions set created_at=?,read=? where id=?",(fmt(t),0 if k>=len(ok)-9 or k%16==0 else 1,i))
for k,i in enumerate(held):
    t=fmt(now-D.timedelta(days=(len(held)-1-k)*1.05,hours=3)); db.execute("update submissions set created_at=?,held_at=? where id=?",(t,t,i))
for i,n,e in forms: db.execute("update forms set email_to=? where id=?",(e,i))
for w,n,c in wl:
    for j in range(c): db.execute("insert into waitlist_entries(id,waitlist_id,email,data,created_at) values(?,?,?,?,?)",(f'{w}{j}',w,f'guest{j+1}@example.com',json.dumps({'name':random.choice(N)}),fmt(now-D.timedelta(hours=(c-j)*9))))
for j,(k,t,v,nt,h) in enumerate([('block','domain','cheap.example','',14),('block','cidr','198.51.100.0/28','',6),('block','email','win@promo.example','blocked from quarantine',3),('block','keyword','crypto pump','',2),('block','keyword','guest post','',5),('allow','email','ada@example.com','regular customer',0)]): db.execute("insert into filter_rules(id,kind,type,value,note,hits) values(?,?,?,?,?,?)",(f'r{j}',k,t,v,nt,h))
db.execute("update users set is_default_password=0"); db.commit()
