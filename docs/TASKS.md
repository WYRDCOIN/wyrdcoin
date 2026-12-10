- add 'send link' support in the frontend by accepting a url with an address and and amount, which shows a confirmation dialog to send to that address.
- investigate if balances given an address are public knowledge and record that info in docs
- create a skelition for the discord bot in go. Do not yet implement features but it will have to support:
  1. query the current user's balance
  2. send to a user
- if balances are non-public add a method to authenticate the discord bot to the backend to allow trusted queries. This can be a shared secret. If they are public skip this step.
- implement querying the current user's balance in the discord bot.
- implement sending to a user in the discord bot this should support both account addresses and discord handles. The flow should redirect the user to the web wallet to confirm the transaction using the 'send link' support implemented above.
