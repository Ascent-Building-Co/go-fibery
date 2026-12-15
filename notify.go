package fibery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// GraphQL sends a query or a mutation to a space's GraphQL endpoint and
// decodes the answer's data into out, which may be nil. An answer with
// errors is an error that holds their messages.
func (c *Client) GraphQL(ctx context.Context, space, query string, out any) error {
	if space == "" {
		return errors.New("fibery: graphql: no space")
	}
	var answer struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	path := "/api/graphql/space/" + strings.ReplaceAll(space, " ", "_")
	if err := c.do(ctx, "POST", path, map[string]string{"query": query}, &answer); err != nil {
		return err
	}
	if len(answer.Errors) > 0 {
		said := make([]string, len(answer.Errors))
		for i, e := range answer.Errors {
			said[i] = e.Message
		}
		return fmt.Errorf("fibery: graphql: %s", strings.Join(said, "; "))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(answer.Data, out); err != nil {
		return fmt.Errorf("fibery: graphql: decode the answer: %w", err)
	}
	return nil
}

// NotifyUsers sends Fibery's own notification about one entity of a
// database, named Space/Database, to the users with these ids: it lands
// in their inbox with the entity. A user who is the token's own is
// notified too, which Fibery leaves out unless asked.
//
// It is a mutation of the space's GraphQL API, notifyUsers. A request that
// fails on its way is tried again as any is, so a notification can
// arrive twice.
func (c *Client) NotifyUsers(ctx context.Context, database, entityID string, userIDs []string, subject, message string) error {
	if entityID == "" || len(userIDs) == 0 {
		return errors.New("fibery: notify: an entity and a user are needed")
	}
	space, _, ok := strings.Cut(database, "/")
	if !ok {
		return fmt.Errorf("fibery: notify: %q is not Space/Database", database)
	}
	field, err := c.graphQLField(ctx, database)
	if err != nil {
		return err
	}
	query := fmt.Sprintf(`mutation { %s(id: {is: %s}) { notifyUsers(to: {id: {in: %s}}, subject: %s, message: %s, notifyAuthor: true) { message } } }`,
		field, quoted(entityID), quoted(userIDs), quoted(subject), quoted(message))
	if err := c.GraphQL(ctx, space, query, nil); err != nil {
		return fmt.Errorf("fibery: notify about %s of %s: %w", entityID, database, err)
	}
	return nil
}

// graphQLField is the name of a database's field in its space's GraphQL
// mutations. Fibery names it as a plural of the database's name, by rules
// of its own ("Customer Batch" is customerBatches), so it is found by the
// type the field answers with, which is named for the space and the
// database: BridgeTestCustomerBatchOperations. A space's names are asked
// for once, and again for a database they lack.
func (c *Client) graphQLField(ctx context.Context, database string) (string, error) {
	space, _, _ := strings.Cut(database, "/")
	fields, ok := c.graphQLFields.Load(space)
	if !ok {
		var schema struct {
			Schema struct {
				MutationType struct {
					Fields []struct {
						Name string `json:"name"`
						Type struct {
							Name string `json:"name"`
						} `json:"type"`
					} `json:"fields"`
				} `json:"mutationType"`
			} `json:"__schema"`
		}
		if err := c.GraphQL(ctx, space, `{ __schema { mutationType { fields { name type { name } } } } }`, &schema); err != nil {
			return "", fmt.Errorf("fibery: graphql: read the schema of %s: %w", space, err)
		}
		byType := map[string]string{}
		for _, f := range schema.Schema.MutationType.Fields {
			byType[letters(f.Type.Name)] = f.Name
		}
		// A database made since is found by asking again: only a space
		// that has the database is remembered.
		if byType[letters(database)+"operations"] == "" {
			return "", fmt.Errorf("fibery: graphql: no database %q", database)
		}
		c.graphQLFields.Store(space, byType)
		fields = byType
	}
	if name := fields.(map[string]string)[letters(database)+"operations"]; name != "" {
		return name, nil
	}
	c.graphQLFields.Delete(space)
	return "", fmt.Errorf("fibery: graphql: no database %q", database)
}

// letters is a name's letters and digits, in lower case.
func letters(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// quoted is a value as GraphQL reads it in a query: text in quotes, a
// list in brackets, as JSON has them.
func quoted(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSpace(b.String())
}
