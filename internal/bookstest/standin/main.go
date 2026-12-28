// Command standin serves a pretend Xero, or QuickBooks with
// "standin quickbooks", to try Hoursettle with. Start Hoursettle with
// HOURSETTLE_ACCOUNTING_URL set to its address. Accounts are kept in memory.
//
// To pay an invoice there, or part of it, open /pay?number=0001&pence=1000.
package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"

	"github.com/morganzwest/hoursettle/internal/bookstest"
)

func main() {
	provider, listen := "xero", "localhost:8090"
	if len(os.Args) > 1 {
		provider = os.Args[1]
	}
	if len(os.Args) > 2 {
		listen = os.Args[2]
	}
	books := bookstest.Handler(provider, "http://"+listen)
	books.AddContact("Harbour Hotels", "accounts@harbour.example")
	books.AddContact("Harbour Hotels (Bristol)", "")
	http.Handle("/", books)
	http.HandleFunc("GET /pay", func(w http.ResponseWriter, r *http.Request) {
		pence, _ := strconv.ParseInt(r.FormValue("pence"), 10, 64)
		books.Change(r.FormValue("number"), func(i *bookstest.Invoice) { i.Paid = pence })
		for _, i := range books.Invoices() {
			fmt.Fprintln(w, i.Number, i.Status, i.Paid, "of", i.Total)
		}
	})
	fmt.Printf("%s on http://%s, for an app with the ID %s and the secret %s\n", provider, listen, bookstest.ClientID, bookstest.ClientSecret)
	log.Fatal(http.ListenAndServe(listen, nil))
}
