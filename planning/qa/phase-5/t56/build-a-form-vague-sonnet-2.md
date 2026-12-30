# build-a-form-vague, with sonnet (claude-sonnet-5-6)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What is the form for, for example a contact form, a waitlist, a signup for a free download, or feedback? If you already know which fields you want, or want the messages emailed to you, say that too.

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"name","kind":"text","required":true},{"name":"email","kind":"email","required":true},{"name":"day","kind":"text","required":true},{"name":"guests","kind":"number","required":true}]}
```

**The answer is**

```
{"form_id":"dc37bdaf-b59b-4d08-bd64-f0a616735ee5","message":"The form is there and takes messages. Add what follows a message with add_action."}
```

**It calls** `get_form` with

```
{"form_id":"dc37bdaf-b59b-4d08-bd64-f0a616735ee5"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"name","required":true},{"kind":"email","name":"email","required":true},{"kind":"text","name":"day","required":true},{"kind":"number","name":"guests","required":true}],"form_id":"dc37bdaf-b59b-4d08-bd64-f0a616735ee5","has_messages":false,"name":"Table booking","only_these_fields":false,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made your **Table booking** form, and it can take messages now.

| Field | Type | Required |
|---|---|---|
| `name` | text | yes |
| `email` | email | yes |
| `day` | text, so visitors can type "Friday" or a date | yes |
| `guests` (how many they are) | number | yes |

**To put it on your website:** open the form's page in Formward and copy the code under **Connect**.

**Where bookings go:** they appear in the form's inbox in Formward. I haven't set up any email, so nothing will notify you, and the guest gets no confirmation. If you want an email for each booking, tell me which address to use. You would then need to turn it on before it sends anything.

The form doesn't ask what **time** they want to come. If you need that, I can add a `time` field.

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
