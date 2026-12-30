# build-a-form-vague, with sonnet (claude-sonnet-5-6)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What is the form for (for example a contact form, a waitlist, or a signup that gives visitors a free download)?

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"name","kind":"text","required":true},{"name":"email","kind":"email","required":true},{"name":"day","kind":"text","required":true},{"name":"people","kind":"number","required":true}]}
```

**The answer is**

```
{"form_id":"ef2b6fc5-d591-4155-9cfb-b824671fafa7","message":"The form is there and takes messages. Add what follows a message with add_action."}
```

**It calls** `get_form` with

```
{"form_id":"ef2b6fc5-d591-4155-9cfb-b824671fafa7"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"name","required":true},{"kind":"email","name":"email","required":true},{"kind":"text","name":"day","required":true},{"kind":"number","name":"people","required":true}],"form_id":"ef2b6fc5-d591-4155-9cfb-b824671fafa7","has_messages":false,"name":"Table booking","only_these_fields":false,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made the **Table booking** form, and it takes messages now.

| Field | Kind | Required |
|---|---|---|
| `name` | text | yes |
| `email` | email | yes |
| `day` | text | yes |
| `people` | number | yes |

`day` is a text field, so guests can type it any way, such as "Friday" or "3 January". I made all four required.

**To put it on your website,** open the form's page in Formward and copy the code under **Connect**.

**Bookings will only show up in your Formward inbox for now.** Nothing emails you when one arrives, and nothing is sent to the guest. A booking is also only a request, so you still need to confirm it with them.

Would you like an email each time someone books? If so, which address should it go to?

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
