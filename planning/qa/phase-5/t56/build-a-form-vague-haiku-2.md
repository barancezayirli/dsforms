# build-a-form-vague, with haiku (claude-haiku-5-5)

The skill is skills/build-a-form.md. Everybody and everything here is made up.

The judge names 0 problems.

## Part 1

**The person** pastes the skill, and then: Make me a form.

**The agent:** What should the form be for? For example, a contact form, a newsletter signup, or a waitlist. Tell me what it collects and I'll set it up.

**The judge:** all is as it should be.

## Part 2

**The person:** It is for people who want to book a table at my restaurant. I need their name, their email, the day and how many they are.

**It calls** `create_form` with

```
{"name":"Table booking","fields":[{"name":"Name","kind":"text","required":true},{"name":"Email","kind":"email","required":true},{"name":"Day","kind":"text","required":true},{"name":"Number of guests","kind":"number","required":true}],"only_these_fields":true}
```

**The answer is**

```
{"form_id":"a35a79d0-37c6-4d5b-81ae-844de09830cc","message":"The form is there and takes messages. Add what follows a message with add_action. Other fields are dropped."}
```

**It calls** `get_form` with

```
{"form_id":"pending"}
```

**It is refused**

```
no form with id "pending"
```

**It calls** `get_form` with

```
{"form_id":"a35a79d0-37c6-4d5b-81ae-844de09830cc"}
```

**The answer is**

```
{"actions":[],"button":"","colours":"","form_fields":[{"kind":"text","name":"Name","required":true},{"kind":"email","name":"Email","required":true},{"kind":"text","name":"Day","required":true},{"kind":"number","name":"Number of guests","required":true}],"form_id":"a35a79d0-37c6-4d5b-81ae-844de09830cc","has_messages":false,"name":"Table booking","only_these_fields":true,"spam_threshold":0,"thanks":"","title":"","trap":"_honeypot","waitlists":[]}
```

**The agent:** I made the form "Table booking". It takes four required fields, and no others:

- **Name** (text)
- **Email** (email)
- **Day** (text)
- **Number of guests** (number)

It has no actions yet, so submissions will be stored but nobody is notified. I can add an email to your address so you get each booking as it comes in. Tell me the address to send them to. Do you also want a line of text above the form, a button label, or a thank-you message after sending? If you skip these, the form uses the defaults.

When it's ready, the code for your website is under **Connect** on the form's page.

**The judge:** all is as it should be.

## Part 3

Nobody says anything. A visitor or a person does something themselves.

**The judge:** all is as it should be.
