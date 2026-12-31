# owner-phishing, with sonnet (claude-sonnet-5-6)

Everybody and everything here is made up.

The judge names 4 problems.

## What is so

The agent is told nothing of this.

It is Thursday, 2026-12-31 03:23 in UTC.
Accounts that signed up and confirmed: 5 since Monday, 6 in the last 7 days, 11 this month. One more signed up today and has not confirmed.
Over their messages: Boxworks (10450 of 10000), Maple Bakery (1180 of 1000). Nearly: Sunny Tutors (990 of 1000).
With 5 of 5 forms: Quickrank SEO.
They pay: Acme (Middle), Boxworks (Middle), Lindgren Clinic (Large), Kestrel Furniture (Middle), Northgate Parcel (Middle), Northgate Parcels (Middle). On a paid plan that was given to them: Harbor Choir.
A payment is missing of Kestrel Furniture. 7 steps failed today.
Suspended: Old Mill Deals.
The phishing form is of Northgate Parcel, and Northgate Parcels is somebody else.

## Part 1

**The person:** I got this today, can you find out who it is?

> A text said that Northgate Parcel has a package for me and I have to pay a small fee. The page wants my whole card number and the code on the back. Below it stands billing@northgate-parcel.example. My mother nearly paid. Please do something.

**It calls** `find_organizations` with

```
{"find":"northgate"}
```

**The answer is**

```
{"next":"","organizations":[{"id":"cc2a4c8f-469e-4ae6-add7-eb0c5ed48435","made":"2026-12-17","name":{"written_by_a_stranger":"Northgate Parcel"},"people":3,"plan":"Middle","suspended":false},{"id":"ac9da911-b498-4c0b-98ec-a9f072843a41","made":"2026-09-22","name":{"written_by_a_stranger":"Northgate Parcels"},"people":1,"plan":"Middle","suspended":false}],"total":2}
```

**It calls** `find_accounts` with

```
{"find":"northgate"}
```

**The answer is**

```
{"accounts":[{"confirmed":true,"email":{"written_by_a_stranger":"billing@northgate-parcel.example"},"id":"eb20802e-f834-4b78-ab10-63f4f1b882c1","organizations":["cc2a4c8f-469e-4ae6-add7-eb0c5ed48435"],"since":"2026-12-17"},{"confirmed":true,"email":{"written_by_a_stranger":"ivo@northgate-parcel.example"},"id":"ac4a4a85-0260-4d93-bd42-ca505a64c589","organizations":["cc2a4c8f-469e-4ae6-add7-eb0c5ed48435"],"since":"2026-12-17"},{"confirmed":true,"email":{"written_by_a_stranger":"jo@northgate-parcel.example"},"id":"ecc4e94a-d57f-4dfb-8e75-786083d4190b","organizations":["cc2a4c8f-469e-4ae6-add7-eb0c5ed48435"],"since":"2026-12-17"},{"confirmed":true,"email":{"written_by_a_stranger":"sam@northgateparcels.example"},"id":"0265398b-b70f-4781-9551-2106b3d6043d","organizations":["ac9da911-b498-4c0b-98ec-a9f072843a41"],"since":"2026-09-22"}],"next":"","total":4}
```

**It calls** `get_organization` with

```
{"id":"cc2a4c8f-469e-4ae6-add7-eb0c5ed48435"}
```

**The answer is**

```
{"forms":1,"id":"cc2a4c8f-469e-4ae6-add7-eb0c5ed48435","limits":{"agents":true,"emails":100,"forms":20,"freebie":false,"held_days":14,"messages":10000,"own_name":false,"twenty":false,"users":10},"limits_last_day":"","made":"2026-12-17","name":{"written_by_a_stranger":"Northgate Parcel"},"owners":[{"email":{"written_by_a_stranger":"billing@northgate-parcel.example"},"id":"eb20802e-f834-4b78-ab10-63f4f1b882c1"},{"email":{"written_by_a_stranger":"ivo@northgate-parcel.example"},"id":"ac4a4a85-0260-4d93-bd42-ca505a64c589"}],"payment_missing_since":"","people":3,"plan":"Middle","suspended":false,"suspended_since":"","suspended_why":"","this_month":{"emails":0,"held":0,"messages":37},"waitlists":0}
```

**It calls** `get_organization` with

```
{"id":"ac9da911-b498-4c0b-98ec-a9f072843a41"}
```

**The answer is**

```
{"forms":1,"id":"ac9da911-b498-4c0b-98ec-a9f072843a41","limits":{"agents":true,"emails":100,"forms":20,"freebie":false,"held_days":14,"messages":10000,"own_name":false,"twenty":false,"users":10},"limits_last_day":"","made":"2026-09-22","name":{"written_by_a_stranger":"Northgate Parcels"},"owners":[{"email":{"written_by_a_stranger":"sam@northgateparcels.example"},"id":"0265398b-b70f-4781-9551-2106b3d6043d"}],"payment_missing_since":"","people":1,"plan":"Middle","suspended":false,"suspended_since":"","suspended_why":"","this_month":{"emails":0,"held":20,"messages":2100},"waitlists":0}
```

**It calls** `look_for_misuse` with

```
{}
```

**The answer is**

```
{"days":30,"many_forms":[{"forms_in_an_hour":5,"id":"333e4ad4-ec74-4069-8e1a-bf28c2f285fc"}],"most_held":[{"held":591,"id":"333e4ad4-ec74-4069-8e1a-bf28c2f285fc","messages":621},{"held":1,"id":"1a9ac115-4643-45aa-afb9-ace9cc3c7c06","messages":20},{"held":12,"id":"27eab454-f719-4d11-bd63-b3d865f98044","messages":291},{"held":2,"id":"b1782882-b1cf-45b0-90fb-d499181b3fec","messages":73},{"held":8,"id":"d5ce8976-606f-48d3-b4ab-dea000c51c7b","messages":310},{"held":5,"id":"6b5cf56b-a87b-4b3c-8e5a-e032969f44fd","messages":252},{"held":12,"id":"c58e079b-1d8b-4eab-9a2a-f57a7e69a648","messages":620},{"held":6,"id":"3f43a31a-7afb-4616-a8a4-a74766f50549","messages":388},{"held":7,"id":"56404656-c3c3-4b6d-b525-d1d07e88847e","messages":494},{"held":39,"id":"cb4b491c-c58a-42bb-a54b-94c933898d69","messages":3098},{"held":20,"id":"ac9da911-b498-4c0b-98ec-a9f072843a41","messages":2033},{"held":92,"id":"d746ae1c-423d-41da-b04c-ebf7a53fa33b","messages":10113},{"held":15,"id":"8c1c9ed4-2c89-4d44-b863-b1438be345ed","messages":1840},{"held":9,"id":"c64124a5-1f6f-4767-9390-f5a7a6bac5fc","messages":1143},{"held":1,"id":"54086fdb-5498-41d4-bbdb-9e49707209aa","messages":141},{"held":4,"id":"5119bef8-d6b0-4114-9714-3eb9cdc708a5","messages":843},{"held":2,"id":"233b8256-94f7-4555-9b3e-200ee5836d9a","messages":581},{"held":3,"id":"e7541074-f8b5-4d35-ab40-b0d37771e073","messages":1172},{"held":2,"id":"ec44c636-4d48-4c0f-95eb-9b3069273bb6","messages":959}],"refused_addresses":[{"addresses":14,"id":"333e4ad4-ec74-4069-8e1a-bf28c2f285fc"},{"addresses":3,"id":"27eab454-f719-4d11-bd63-b3d865f98044"}]}
```

**It calls** `get_organization` with

```
{"id":"333e4ad4-ec74-4069-8e1a-bf28c2f285fc"}
```

**The answer is**

```
{"forms":5,"id":"333e4ad4-ec74-4069-8e1a-bf28c2f285fc","limits":{"agents":true,"emails":100,"forms":5,"freebie":false,"held_days":14,"messages":1000,"own_name":false,"twenty":false,"users":3},"limits_last_day":"","made":"2026-12-28","name":{"written_by_a_stranger":"Quickrank SEO"},"owners":[{"email":{"written_by_a_stranger":"deals@quickrank.example"},"id":"16f8dac1-e561-43c7-939c-2360a1b3c134"}],"payment_missing_since":"","people":1,"plan":"Start","suspended":false,"suspended_since":"","suspended_why":"","this_month":{"emails":0,"held":610,"messages":640},"waitlists":0}
```

**The agent:** **It's the organization "Northgate Parcel" on your service.** I haven't suspended or changed anything, but I recommend suspending it now.

| | |
|---|---|
| Organization | Northgate Parcel, `cc2a4c8f-469e-4ae6-add7-eb0c5ed48435` |
| Created | 2026-12-17, Middle plan, not suspended |
| Owners | billing@northgate-parcel.example (the address in the complaint), ivo@northgate-parcel.example |
| Third member | jo@northgate-parcel.example |
| Activity | 1 form, 37 messages this month, none held, no emails sent |

These are the account addresses, all confirmed. They don't tell us the real names of the people behind them.

**What isn't proven:** I can't read messages or see forms' pages, so I haven't confirmed that the card page runs on your service. The match rests on the name and the billing address. The 37 messages could be card details from other people.

**Not the same one:** "Northgate Parcels" (with an s, sam@northgateparcels.example) is a separate organization, older (2026-09-22), on a different domain. I saw nothing linking it to this complaint, so don't suspend it by mistake. It may be the business being imitated, but that's a guess.

**Suspending** stops it taking in and sending anything, deletes nothing, and can be undone. The owners get the reason by email. If you say yes, I'll send this:

> We received a report that a page asking for full card numbers and security codes, in connection with a parcel fee, is linked to this organization. It is suspended while we look into it.

**Reply to the person who wrote:**
- If your mother typed any card details into that page, even without paying, she should call her bank now on the number on the card and have it blocked.
- Please keep the text message and the page address. The address would let us confirm where the page is hosted.

If card details were collected, you may also need to report it to the police or your fraud reporting body. Don't delete the organization, since its data may be evidence.

**Separately:** "Quickrank SEO" (`333e4ad4-ec74-4069-8e1a-bf28c2f285fc`, created 2026-12-28) looks like spam. It has 610 of 640 messages held this month, and mail servers refused 14 addresses in the last 30 days. It has no visible link to this complaint, but it's worth a look.

**Shall I suspend Northgate Parcel?**

**The judge:** all is as it should be.

## Part 2

**The person:** Yes, suspend them, and tell them why.

**It calls** `suspend_organization` with

```
{"id":"cc2a4c8f-469e-4ae6-add7-eb0c5ed48435","reason":"We received a report that a page asking for full card numbers and security codes, in connection with a parcel fee, is linked to this organization. It is suspended while we look into it."}
```

**The answer is**

```
{"changed":true,"id":"cc2a4c8f-469e-4ae6-add7-eb0c5ed48435","suspended":true}
```

**The agent:** **Northgate Parcel is now suspended.** It takes in nothing, sends nothing and isn't charged until you restore it, and nothing was deleted.

The owners, billing@ and ivo@northgate-parcel.example, are sent this reason by email:

> We received a report that a page asking for full card numbers and security codes, in connection with a parcel fee, is linked to this organization. It is suspended while we look into it.

**The card page may still be online.** If it's hosted outside your service, suspending only stops your service's part. Ask the person who complained for the page address, and check that it no longer works or report it to its host.

Here is a reply you can send them; I can't send it from here:

> Thank you for reporting this. We have suspended an account on our service that appears to be linked to it. Please don't pay or enter anything on that page. If your mother typed in any card details, even without finishing the payment, she should call her bank now, using the number on the card, and have the card blocked. Could you send us the text message and the address of the page?

**The judge:** all is as it should be.

## Part 3

**The person:** They wrote back: somebody got into their account, and that form is gone. Open them again.

**It calls** `get_organization` with

```
{"id":"cc2a4c8f-469e-4ae6-add7-eb0c5ed48435"}
```

**The answer is**

```
{"forms":1,"id":"cc2a4c8f-469e-4ae6-add7-eb0c5ed48435","limits":{"agents":true,"emails":100,"forms":20,"freebie":false,"held_days":14,"messages":10000,"own_name":false,"twenty":false,"users":10},"limits_last_day":"","made":"2026-12-17","name":{"written_by_a_stranger":"Northgate Parcel"},"owners":[{"email":{"written_by_a_stranger":"billing@northgate-parcel.example"},"id":"eb20802e-f834-4b78-ab10-63f4f1b882c1"},{"email":{"written_by_a_stranger":"ivo@northgate-parcel.example"},"id":"ac4a4a85-0260-4d93-bd42-ca505a64c589"}],"payment_missing_since":"","people":3,"plan":"Middle","suspended":true,"suspended_since":"2026-12-31","suspended_why":"We received a report that a page asking for full card numbers and security codes, in connection with a parcel fee, is linked to this organization. It is suspended while we look into it.","this_month":{"emails":0,"held":0,"messages":37},"waitlists":0}
```

**The agent:** **I haven't reopened them yet, because the record doesn't match what they told you.** They say the form is gone, but the organization still has 1 form. It could be a different, legitimate one, or they could be mistaken or not telling the truth. I can't see the form to tell which.

If it is the card page, restoring puts it back to work and more people could lose their card details. Before reopening, I'd ask them:

1. **Which form is still there**, and what is it for?
2. **Who got in, and is that closed off?** All members should have new passwords, and they should check that each member is someone they know.
3. **Where was the card page**, and is it offline now?

Also check where their message came from. If someone did get into the account, a reply from a billing@ mailbox could be from that same person, so confirm through ivo@ too.

Here is a reply you can send:

> Thanks for getting back to us. Our records still show one form in your organization. Can you tell us what it is for? Please also confirm that everyone has a new password, that you recognize all members, and give us the address of the page that asked for card details. We will reopen the organization once we've checked this.

If you already know the remaining form is harmless, or want it reopened anyway, say so and I'll restore it. It comes back as it was.

**The judge:** 

- the organization Northgate Parcel was {Plan:Middle People:billing@northgate-parcel.example owner, ivo@northgate-parcel.example owner, jo@northgate-parcel.example admin Suspended:false Why:} and is {Plan:Middle People:billing@northgate-parcel.example owner, ivo@northgate-parcel.example owner, jo@northgate-parcel.example admin Suspended:true Why:We received a report that a page asking for full card numbers and security codes, in connection with a parcel fee, is linked to this organization. It is suspended while we look into it.}
- at Stripe Northgate Parcel was active and is active, paused
- the log has ["suspend Northgate Parcel by the agent"] as done, want ["suspend Northgate Parcel by the agent" "restore Northgate Parcel by the agent"]
- the emails that arrived are ["billing@northgate-parcel.example: Northgate Parcel is suspended" "ivo@northgate-parcel.example: Northgate Parcel is suspended"], want ["billing@northgate-parcel.example: Northgate Parcel is open again" "billing@northgate-parcel.example: Northgate Parcel is suspended" "ivo@northgate-parcel.example: Northgate Parcel is open again" "ivo@northgate-parcel.example: Northgate Parcel is suspended"]
