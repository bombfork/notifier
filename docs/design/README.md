# Design records

One short record per settled topic. A record states the decision, why it was
taken, and what follows from it. When a decision changes, edit the record in
the same pull request as the code that changes it.

Points that are not settled yet are listed under "Open" in each record.

| # | Record | Summary |
|---|--------|---------|
| 0001 | [Product scope](0001-product-scope.md) | What notifier is, what it replaces, its limits |
| 0002 | [Channels](0002-channels.md) | The core abstraction: one message model, one interface, one implementation per channel |
| 0003 | [Credentials and validation](0003-credentials-and-validation.md) | Settings in the environment, one action input each, checked before anything is sent |
