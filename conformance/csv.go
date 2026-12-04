package conformance

// CSV is the harness's own edge set for CSV, after RFC 4180: what its grammar accepts (accept), what
// it rejects (reject), and the inputs it does not define that parsers commonly take: line ends other
// than CRLF, a byte order mark, bytes outside its TEXTDATA, records of different lengths (either).
// harness is the commit of the harness, which the corpus is pinned to.
func CSV(harness string) Corpus {
	c := Corpus{Grammar: "csv", Name: "RFC 4180 edge set", Source: "https://github.com/syntaxir/bench/blob/" + harness + "/conformance/csv.go",
		Revision: harness, Licence: "Apache-2.0 (the harness's)"}
	for _, e := range csvCases {
		c.Cases = append(c.Cases, Input{Name: e.name, Expect: e.expect, Data: []byte(e.data)})
	}
	return c
}

var csvCases = []struct{ name, expect, data string }{
	{"empty_file", Accept, ""},
	{"one_field", Accept, "a"},
	{"crlf_records", Accept, "a,b\r\nc,d\r\n"},
	{"no_final_crlf", Accept, "a,b\r\nc,d"},
	{"header", Accept, "h1,h2\r\nv1,v2\r\n"},
	{"empty_fields", Accept, ",,\r\n"},
	{"spaces_kept", Accept, " a , b \r\n"},
	{"quoted", Accept, "\"a\",\"b\"\r\n"},
	{"quoted_comma", Accept, "\"a,b\",c\r\n"},
	{"quoted_crlf", Accept, "\"a\r\nb\",c\r\n"},
	{"doubled_quote", Accept, "\"a\"\"b\"\r\n"},
	{"quoted_empty", Accept, "\"\"\r\n"},
	{"only_doubled_quote", Accept, "\"\"\"\"\r\n"},
	{"quoted_last_no_crlf", Accept, "a,\"b\""},
	{"bare_quote_in_field", Reject, "a\"b,c\r\n"},
	{"quote_ends_unquoted_field", Reject, "abc\"\r\n"},
	{"text_after_closing_quote", Reject, "\"a\"b,c\r\n"},
	{"quote_inside_quoted", Reject, "\"a\"b\"\r\n"},
	{"unterminated_quote", Reject, "\"abc\r\n"},
	{"unterminated_after_doubled", Reject, "\"a\"\"\r\n"},
	{"single_quote_char", Reject, "\""},
	{"space_before_quote", Reject, " \"a\",b\r\n"},
	{"space_after_quote", Reject, "\"a\" ,b\r\n"},
	{"lf_line_ends", Either, "a,b\nc,d\n"},
	{"quoted_lf", Either, "\"a\nb\"\n"},
	{"cr_line_ends", Either, "a,b\rc,d\r"},
	{"lone_cr_in_field", Either, "a\rb,c\r\n"},
	{"quoted_lone_cr", Either, "\"a\rb\"\r\n"},
	{"cr_before_crlf", Either, "a\r\r\n"},
	{"blank_line_between", Either, "a\r\n\r\nb\r\n"},
	{"trailing_blank_lines", Either, "a\r\n\r\n\r\n"},
	{"only_lf", Either, "\n"},
	{"varying_field_counts", Either, "a,b,c\r\na\r\n"},
	{"tab", Either, "a\tb,c\r\n"},
	{"nul", Either, "a\x00b\r\n"},
	{"utf8", Either, "é,ü\r\n"},
	{"utf8_quoted", Either, "\"é,ü\"\r\n"},
	{"invalid_utf8", Either, "\xff,a\r\n"},
	{"invalid_utf8_quoted", Either, "\"\xff\",a\r\n"},
	{"bom", Either, "\xef\xbb\xbfa,b\r\n"},
	{"bom_quoted", Either, "\xef\xbb\xbf\"a\",b\r\n"},
}
