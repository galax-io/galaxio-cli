package codegen

import (
	"reflect"
	"testing"
)

func TestLowerCamel(t *testing.T) {
	t.Parallel()

	if got := LowerCamel("Pet Admin API"); got != "petAdminApi" {
		t.Fatalf("expected petAdminApi, got %q", got)
	}
}

func TestDeriveNameWord(t *testing.T) {
	t.Parallel()

	tests := []struct {
		input string
		want  string
	}{
		{input: "Orders API", want: "ordersapi"},
		{input: "orders-api", want: "ordersapi"},
		{input: "", want: "generated"},
		{input: "2026-load", want: "project2026load"},
		{input: "٢ load", want: "project٢load"},
		{input: "type", want: "projecttype"},
		{input: "For", want: "projectfor"},
		{input: "macro", want: "projectmacro"},
		{input: "typed", want: "typed"},
		{input: "http", want: "http"},
		{input: "given", want: "given"},
	}

	for _, tt := range tests {
		if got := DeriveNameWord(tt.input); got != tt.want {
			t.Fatalf("DeriveNameWord(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

func TestSplitWords(t *testing.T) {
	t.Parallel()

	got := SplitWords("PetAdmin/{petId}/create-order")
	want := []string{"Pet", "Admin", "pet", "Id", "create", "order"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("SplitWords() = %#v, want %#v", got, want)
	}
}

func TestLowerCamelKeepsTheLettersOfEveryAlphabet(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]string{
		"создать заказ": "создатьЗаказ",
		"Заказы":        "заказы",
		"überweisung é": "überweisungÉ",
		"создатьЗаказ":  "создатьЗаказ",
	} {
		if got := LowerCamel(value); got != want {
			t.Errorf("LowerCamel(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestSplitWordsBreaksAtEverythingButLettersAndDigits(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]string{
		"a+b=c":            "aBC",
		"Price > 5 = ok":   "price5Ok",
		"a`b|c~d^e$f":      "aBCDEF",
		"$filter":          "filter",
		"\u200bzero\u200b": "zero",
	} {
		if got := LowerCamel(value); got != want {
			t.Errorf("LowerCamel(%q) = %q, want %q", value, got, want)
		}
	}
}
