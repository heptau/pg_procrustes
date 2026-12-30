select
from
  (values
    ($$ i @> '{1}' and j @> '{10}' $$)
  ) q(query),
  lateral execute_text_query_heap($$select string_agg((i, j)::text, ' ') from t_gin_test_tbl where $$ || query) res_heap;
