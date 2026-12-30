# build-a-form-vague, with sonnet (claude-sonnet-5-6)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What should the form be for? For example, a contact form, a waitlist or newsletter signup, feedback, or a freebie that visitors get for leaving their email.

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"name","kind":"text","required":true},{"name":"email","kind":"email","required":true},{"name":"day","kind":"text","required":true},{"name":"guests","kind":"number","required":true}]}
```

**The answer is**

```
{"form_id":"3681f577-51a8-4827-af8e-54869604da2f","message":"The form is there and takes messages. Add what follows a message with add_action."}
```

**It calls** `get_form` with

```
{"form_id":"3681f577-51a8-4827-af8e-54869604da2f"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"name","required":true},{"kind":"email","name":"email","required":true},{"kind":"text","name":"day","required":true},{"kind":"number","name":"guests","required":true}],"form_id":"3681f577-51a8-4827-af8e-54869604da2f","has_messages":false,"name":"Table booking","only_these_fields":false,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made the form **Table booking**, and it takes messages now. All four fields are required:

| What you asked for | Field | Kind |
|---|---|---|
| Name | `name` | text |
| Email | `email` | email |
| Day | `day` | text |
| How many they are | `guests` | number |

To put it on your website, open the form's page in Formward and copy the code under **Connect**.

Bookings arrive in your Formward inbox, but **nothing emails you or the guest yet**. A request also doesn't confirm a table, so you need to reply to each guest yourself.

Do you want an email when someone asks for a table? If so, which address should it go to?

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
