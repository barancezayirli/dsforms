# build-a-form-vague, with haiku (claude-haiku-5-5)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What should the form be for? For example, a contact form, a newsletter signup, or a booking request. Tell me what it should collect, and whether you want submissions emailed to you.

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"Name","kind":"text","required":true},{"name":"Email","kind":"email","required":true},{"name":"Date","kind":"text","required":true},{"name":"Number of guests","kind":"number","required":true}],"title":"Book a table","button":"Request booking","thanks":"Thank you. We have your booking request and will reply to your email to confirm."}
```

**The answer is**

```
{"form_id":"fa2b2b85-a3aa-44e5-8f91-7e0eae805bba","message":"The form is there and takes messages. Add what follows a message with add_action."}
```

**It calls** `get_form` with

```
{"form_id":"fa2b2b85-a3aa-44e5-8f91-7e0eae805bba"}
```

**The answer is**

```
{"actions":[],"button":"Request booking","colours":"","form_fields":[{"kind":"text","name":"Name","required":true},{"kind":"email","name":"Email","required":true},{"kind":"text","name":"Date","required":true},{"kind":"number","name":"Number of guests","required":true}],"form_id":"fa2b2b85-a3aa-44e5-8f91-7e0eae805bba","has_messages":false,"name":"Table booking","only_these_fields":false,"spam_threshold":0,"thanks":"Thank you. We have your booking request and will reply to your email to confirm.","title":"Book a table","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made the table booking form. It asks for name, email, date and number of guests, and all four are required.

Right now it has no actions, so a booking would be saved but nobody would be told about it. I need the address where you want booking requests emailed. Send it to me and I'll add that action. Adding it is a one-way step, so I'll check with you before I set it up.

The form is ready on the page, and the code for your website is under **Connect** on the form's page. Its form ID is `fa2b2b85-a3aa-44e5-8f91-7e0eae805bba`.

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
