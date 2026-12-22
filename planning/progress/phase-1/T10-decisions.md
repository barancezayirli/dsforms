# T10 decisions (lead)

- The new message's footer has "Change it", as in the picture; it leads to the form's settings.
- The daily list says how many are waiting, not how many were held today.
- Someone taken off a waitlist while an email goes out still gets it, as today.
- A held message without a name, an email or a "from" is named by its subject.
- An address in an owner's own text that has a blank to fill in ("{{email}}") is shown as text, not as a link.
- A waitlist email ends with "You get this because you joined <waitlist>".
- Who wrote, which field is the text and how a list cuts it are decided in one package, `internal/sender`, for pages and emails alike.
- In waitlist emails a person's name is one line of at most 100 characters, and is left out when it holds a web address.
- A mail server has 30 seconds for each step, and 5 minutes to confirm an email. An email that was handed over and not confirmed isn't sent again.
- An SMTP_FROM that an older version sent with keeps working: the first address in it is used, and without one the login's address with the typed text as the name.
- What a person typed takes its own direction (right to left or left to right) in emails. The admin pages get the same in T13.
- "And 78 more" stands after the last row, before the button. The daily list's subject says the same as its title.
- An empty name takes the blank before it along: "Hi {{name}}," gives "Hi,".
