namespace go account

include "account.thrift"

service AccountService {
    account.CreateAccountResp CreateAccount(1: account.CreateAccountReq req) (api.post = "/account/create"),
    account.ListAccountsResp ListAccounts(1: account.ListAccountsReq req) (api.get = "/account/list"),
}
