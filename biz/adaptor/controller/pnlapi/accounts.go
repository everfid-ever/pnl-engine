package pnlapi

import (
	"net/http"
	"time"

	"github.com/everfid-ever/pnl-engine/biz/application/dto"
)

type accountView struct {
	ID        string    `json:"account_id"`
	Name      string    `json:"name"`
	Version   string    `json:"data_version"`
	CreatedAt time.Time `json:"created_at"`
}

func accountDTO(a dto.Account) accountView {
	return accountView{a.ID, a.Name, uintString(a.DataVersion), a.CreatedAt.UTC()}
}

func (a *API) createAccount(w http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, ""); err != nil {
		return reply{}, err
	}
	b, err := readBody(w, r)
	if err != nil {
		return reply{}, err
	}
	m, err := object(b, "account_id name", "account_id name", "")
	if err != nil {
		return reply{}, err
	}
	id, err := stringField(m, "account_id", "")
	if err != nil {
		return reply{}, err
	}
	name, err := stringField(m, "name", "")
	if err != nil {
		return reply{}, err
	}
	account, created, err := a.service.CreateAccount(r.Context(), id, name)
	if err != nil {
		return reply{}, err
	}
	status := 200
	if created {
		status = 201
	}
	return reply{status, accountDTO(account), versionMeta(account.DataVersion, account.RulesVersion, "")}, nil
}

func (a *API) accounts(_ http.ResponseWriter, r *http.Request) (reply, error) {
	if _, err := parameters(r, ""); err != nil {
		return reply{}, err
	}
	accounts, err := a.service.ListAccounts(r.Context())
	if err != nil {
		return reply{}, err
	}
	items := []accountView{}
	for _, account := range accounts {
		items = append(items, accountDTO(account))
	}
	return reply{data: struct {
		Items []accountView `json:"items"`
	}{items}}, nil
}
