package gobeansack_test

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/soumitsalman/cafecito-api-platform/apis/beans/db"
	"github.com/stretchr/testify/require"
)

func TestVectorCandidateBoundaryTies(t *testing.T) {
	conn_string := os.Getenv("PG_CONNECTION_STRING")
	if conn_string == "" {
		t.Skip("PG_CONNECTION_STRING is required for isolated vector tie fixtures")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, conn_string)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, conn.Close(context.Background())) })
	schema := "beans_vector_ties_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	schema_sql := pgx.Identifier{schema}.Sanitize()
	_, err = conn.Exec(ctx, "CREATE SCHEMA "+schema_sql)
	require.NoError(t, err)
	t.Cleanup(func() {
		_, err := conn.Exec(context.Background(), "DROP SCHEMA "+schema_sql+" CASCADE")
		require.NoError(t, err)
	})
	_, err = conn.Exec(ctx, "CREATE TABLE "+schema_sql+`.beans (
		id uuid PRIMARY KEY, created timestamptz, embedding public.vector(3),
		source_id uuid, title text, summary text, image_url text,
 url text, base_url text, domain_name text, site_name text, favicon text, related bigint DEFAULT 1,
		categories text[], entities text[], regions text[],
		trend_score double precision, mentions bigint, comments bigint,
		likes bigint, subscribers bigint
	)`)
	require.NoError(t, err)
	for _, view := range []string{"latest_beans_view", "trending_beans_view"} {
		_, err := conn.Exec(ctx, "CREATE VIEW "+schema_sql+"."+view+" AS SELECT *, id AS cluster_id FROM "+schema_sql+".beans")
		require.NoError(t, err)
	}
	// More tied rows than either candidate limit (8 or 16 at page size 1).
	// The last inserted row wins recency, trend score, and cluster UUID order.
	first_id := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for number := 24; number >= 1; number-- {
		id := uuid.MustParse(fmt.Sprintf("00000000-0000-0000-0000-%012d", number))
		_, err := conn.Exec(ctx, "INSERT INTO "+schema_sql+`.beans
			(id, created, embedding, source_id, title, trend_score, url, base_url)
			VALUES ($1, $2, '[1,1,0]', $1, $3, $4, $3, 'https://example.test')`,
			id, created.Add(-time.Duration(number)*time.Minute), id.String(), float64(25-number))
		require.NoError(t, err)
	}
	// Force exact scans to isolate boundary truncation from ANN recall.
	options := url.Values{
		"search_path": {schema + ",public"}, "enable_indexscan": {"off"}, "enable_bitmapscan": {"off"},
	}
	test_conn_string := conn_string
	if strings.HasPrefix(conn_string, "postgres://") || strings.HasPrefix(conn_string, "postgresql://") {
		conn_url, err := url.Parse(conn_string)
		require.NoError(t, err)
		query := conn_url.Query()
		for key := range options {
			query.Set(key, options.Get(key))
		}
		conn_url.RawQuery = query.Encode()
		test_conn_string = conn_url.String()
	} else {
		for key := range options {
			test_conn_string += " " + key + "=" + options.Get(key)
		}
	}
	sack := db.NewPGSack(ctx, test_conn_string)
	t.Cleanup(sack.Close)
	for _, distance := range []float64{0, 0.5} {
		t.Run(fmt.Sprintf("distance_%g", distance), func(t *testing.T) {
			filters := db.BeanFilters{Embedding: []float32{1, 0, 0}, Distance: distance}
			for _, query := range []struct {
				name string
				run  func(context.Context, db.BeanFilters, db.PageRequest, string) (db.Page[db.Bean], error)
			}{
				{"latest", sack.QueryLatestBeans},
				{"trending", sack.QueryTrendingBeans},
			} {
				t.Run(query.name, func(t *testing.T) {
					page, err := query.run(ctx, filters, db.PageRequest{Limit: 1}, "id, created, trend_score")
					require.NoError(t, err)
					require.Len(t, page.Items, 1)
					require.Equal(t, first_id, page.Items[0].ID)
					require.NotNil(t, page.NextCursor)
				})
			}
			t.Run("clusters", func(t *testing.T) {
				page, err := sack.QueryClusters(ctx, db.ClusterFilters{BeanFilters: filters, MinBeanCount: 1}, db.PageRequest{Limit: 1})
				require.NoError(t, err)
				require.Len(t, page.Items, 1)
				require.Equal(t, first_id, page.Items[0].ID)
				require.Equal(t, first_id.String(), page.Items[0].Title.String)
				require.NotNil(t, page.NextCursor)
				next, err := sack.QueryClusters(ctx, db.ClusterFilters{BeanFilters: filters, MinBeanCount: 1}, db.PageRequest{Limit: 1, Cursor: page.NextCursor})
				require.NoError(t, err)
				require.Len(t, next.Items, 1)
				require.Equal(t, uuid.MustParse("00000000-0000-0000-0000-000000000002"), next.Items[0].ID)
			})
		})
	}
}
