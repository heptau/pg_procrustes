-- 2. FOUND and ROW_COUNT via GET DIAGNOSTICS
CREATE OR REPLACE FUNCTION check_found(p_id integer) RETURNS boolean AS $$
DECLARE
  n integer;
BEGIN
  SELECT 1 INTO n FROM users WHERE id = p_id;
  IF NOT found THEN
    RETURN false;
  END IF;
  GET DIAGNOSTICS n = row_count;
  RETURN n > 0;
END;
$$ LANGUAGE plpgsql
;

-- 2. Inline SQL body with multiple statements
CREATE OR REPLACE FUNCTION reset_counters() RETURNS void AS $$
UPDATE stats SET count = 0 WHERE updated_at < now() - interval '1 day'; DELETE FROM temp_logs WHERE created_at < now() - interval '7 days';
$$ LANGUAGE sql
;

-- 2. PERFORM, ELSIF, LOOP, EXIT
CREATE OR REPLACE FUNCTION test_control(n integer) RETURNS void AS $$
DECLARE
  i integer := 0;
BEGIN
  perform pg_sleep(0);
  loop
    exit when i >= n;
    if i = 0 then
      raise notice 'first iteration';
    elsif i = 1 then
      raise notice 'second iteration';
    else
      raise notice 'iteration %', i;
    end if;
    i := i + 1;
  end loop;
END;
$$ LANGUAGE plpgsql
;

-- 3. WHILE loop
CREATE OR REPLACE FUNCTION test_while(n integer) RETURNS integer AS $$
DECLARE
  total integer := 0;
  i integer := 1;
BEGIN
  while i <= n loop
    total := total + i;
    i := i + 1;
  end loop;
  RETURN total;
END;
$$ LANGUAGE plpgsql
;

-- CTEs (WITH), window functions, subqueries, UNION, EXCEPT.
-- Tests all SELECT sub-features in one query set.

WITH RECURSIVE org_tree AS (
    SELECT id, parent_id, name, 1 AS depth
    FROM public.departments
    WHERE parent_id IS NULL

    UNION ALL

    SELECT d.id, d.parent_id, d.name, ot.depth + 1
    FROM public.departments AS d
    INNER JOIN org_tree AS ot ON ot.id = d.parent_id
    WHERE ot.depth < 10
),
monthly_revenue AS (
    SELECT
        date_trunc('month', o.created_at)            AS month,
        d.id                                          AS dept_id,
        d.name                                        AS dept_name,
        sum(o.total)                                  AS revenue,
        count(DISTINCT o.user_id)                     AS customers
    FROM public.orders AS o
    INNER JOIN public.users AS u   ON u.id = o.user_id
    INNER JOIN public.departments AS d ON d.id = u.dept_id
    WHERE o.status = 'paid'
      AND o.created_at >= date_trunc('year', CURRENT_DATE)
    GROUP BY 1, 2, 3
),
ranked AS (
    SELECT
        month,
        dept_id,
        dept_name,
        revenue,
        customers,
        lag(revenue)  OVER (PARTITION BY dept_id ORDER BY month)       AS prev_revenue,
        rank()        OVER (PARTITION BY month   ORDER BY revenue DESC) AS revenue_rank,
        sum(revenue)  OVER (PARTITION BY month)                         AS month_total,
        avg(revenue)  OVER (PARTITION BY dept_id ORDER BY month ROWS BETWEEN 2 PRECEDING AND CURRENT ROW) AS moving_avg
    FROM monthly_revenue
)
SELECT
    month,
    dept_id,
    dept_name,
    revenue,
    customers,
    COALESCE(revenue - prev_revenue, 0)          AS delta,
    round(revenue / NULLIF(month_total, 0) * 100, 2) AS pct_of_month,
    round(moving_avg, 2)                          AS moving_avg_3m,
    revenue_rank
FROM ranked
WHERE revenue_rank <= 5

UNION ALL

SELECT
    NULL::timestamp AS month,
    NULL::integer   AS dept_id,
    'TOTAL'         AS dept_name,
    sum(revenue)    AS revenue,
    sum(customers)  AS customers,
    NULL            AS delta,
    100.00          AS pct_of_month,
    NULL            AS moving_avg_3m,
    NULL            AS revenue_rank
FROM ranked

ORDER BY month NULLS LAST, revenue_rank
;

-- DDL layout: CREATE TABLE column list and ALTER TABLE actions, one per line, aligned.
create table if not exists public.Accounts (id bigint not null generated always as identity, tenant_id integer not null, code varchar(64) not null default 'x', balance numeric(18,4) not null default 0, -- money
 created_at timestamptz not null default now(), constraint accounts_pkey primary key (id), constraint accounts_tenant_fk foreign key (tenant_id) references public.tenants (id) on delete cascade) with (fillfactor = 70)
;

-- MERGE: target, USING source, ON condition and WHEN actions each get their own line.
merge into public.Accounts as tgt using (select id, amount from staging where ok) as src on tgt.id = src.id and tgt.active
when matched and src.amount > 0 then update set balance = tgt.balance + src.amount, updated = now()
when matched then delete
when not matched then insert (id, balance) values (src.id, case when src.amount > 0 then src.amount else 0 end)
when not matched by source then do nothing
;

-- PL/pgSQL: comprehensive single function covering DECLARE, IF/ELSIF/ELSE,
-- WHILE loop, FOR loop, CASE (simple + searched), EXCEPTION.

CREATE OR REPLACE FUNCTION ledger.post_transaction(
    p_account_id  bigint,
    p_amount      numeric,
    p_currency    character varying,
    p_type        character varying,
    p_ref         text DEFAULT NULL
) RETURNS bigint
LANGUAGE plpgsql AS $$
DECLARE
    v_balance    numeric;
    v_status     character varying;
    v_tx_id      bigint;
    v_rate       numeric;
    v_i          integer := 0;
BEGIN
    -- Validate inputs
    IF p_amount <= 0 THEN
RAISE EXCEPTION 'amount must be positive, got %', p_amount;
END IF;

    IF p_type NOT IN ('credit', 'debit', 'transfer') THEN
RAISE EXCEPTION 'unknown transaction type: %', p_type;
END IF;

    -- Fetch account with lock
    SELECT balance, status
      INTO v_balance, v_status
      FROM ledger.accounts
     WHERE id = p_account_id
       FOR UPDATE;

    IF NOT FOUND THEN
RAISE EXCEPTION 'account % not found', p_account_id;
END IF;

    IF v_status <> 'active' THEN
RAISE EXCEPTION 'account % is %, expected active', p_account_id, v_status;
END IF;

    -- Currency conversion
    IF p_currency <> 'CZK' THEN
SELECT rate INTO v_rate FROM ledger.fx_rates WHERE from_currency = p_currency AND to_currency = 'CZK' AND valid_on = CURRENT_DATE;
IF NOT FOUND THEN
RAISE EXCEPTION 'no FX rate for % on %', p_currency, CURRENT_DATE;
END IF;
p_amount := p_amount * v_rate;
END IF;

    -- Apply transaction using simple CASE
    CASE p_type
WHEN 'credit' THEN
v_balance := v_balance + p_amount;
WHEN 'debit' THEN
IF v_balance < p_amount THEN
RAISE EXCEPTION 'insufficient funds: balance=%, requested=%', v_balance, p_amount;
END IF;
v_balance := v_balance - p_amount;
WHEN 'transfer' THEN
v_balance := v_balance + p_amount;
END CASE;

    UPDATE ledger.accounts SET balance = v_balance, updated_at = NOW() WHERE id = p_account_id;

    -- Log with searched CASE for priority
    CASE
WHEN p_amount > 10000 THEN
RAISE NOTICE 'large transaction: % % on account %', p_amount, p_currency, p_account_id;
WHEN p_amount > 1000 THEN
RAISE NOTICE 'medium transaction: %', p_amount;
ELSE
NULL;
END CASE;

    INSERT INTO ledger.transactions (account_id, amount, currency, tx_type, ref, created_at)
    VALUES (p_account_id, p_amount, p_currency, p_type, p_ref, NOW())
    RETURNING id INTO v_tx_id;

    -- FOR loop: write audit entries for each related account
    FOR v_i IN 1..3 LOOP
INSERT INTO ledger.audit (tx_id, pass, recorded_at) VALUES (v_tx_id, v_i, NOW());
END LOOP;

    RETURN v_tx_id;

EXCEPTION
    WHEN foreign_key_violation THEN
RAISE EXCEPTION 'referential integrity failure for account %', p_account_id;
    WHEN numeric_value_out_of_range THEN
RAISE EXCEPTION 'amount % overflows account balance type', p_amount;
END;
$$
;

-- SQL-level CASE expressions: simple and searched, in SELECT, WHERE, ORDER BY.
-- Tests case.break=always and case.indent=indent.

SELECT o.id,
    o.status,
    CASE o.status
   WHEN 'pending' THEN 0
   WHEN 'paid' THEN 1
   WHEN 'shipped' THEN 2
   WHEN 'delivered' THEN 3
   WHEN 'cancelled' THEN -1
   ELSE -99
END                                              AS status_code,
    CASE
   WHEN o.total > 1000 THEN 'high'
   WHEN o.total > 100 THEN 'medium'
   ELSE 'low'
END                                              AS value_tier,
    CASE
   WHEN o.shipped_at IS NOT NULL AND o.delivered_at IS NOT NULL THEN age(o.delivered_at, o.shipped_at)
   WHEN o.shipped_at IS NOT NULL THEN age(now(), o.shipped_at)
   ELSE NULL
END                                              AS transit_time,
    COALESCE(
        CASE WHEN o.discount > 0 THEN o.total * (1 - o.discount / 100.0) END,
        o.total
    )                                                AS net_total
FROM public.orders AS o
WHERE CASE
   WHEN o.status = 'cancelled' THEN o.cancelled_at > now() - interval '30 days'
   ELSE TRUE
END
ORDER BY CASE o.status
   WHEN 'pending' THEN 1
   WHEN 'paid' THEN 2
   WHEN 'shipped' THEN 3
   ELSE 99
END,
    o.created_at DESC
;

CREATE OPERATOR CLASS c FOR TYPE g USING gist AS
    OPERATOR 13 <-> FOR ORDER BY pg_catalog.float_ops,
    OPERATOR 14 <#> FOR ORDER BY pg_catalog.float_ops
;

CREATE OR REPLACE FUNCTION g(IN sql text, INOUT name text DEFAULT 'a')
RETURNS text AS $BODY$
DECLARE
  type text := 'x';
  key integer;
  data record;
BEGIN
  FOR data IN SELECT * FROM t WHERE t.type = type LOOP
    key = key + 1;
  END LOOP;
  FOREACH key IN ARRAY ARRAY[1,2] LOOP
    name = name || key::text;
  END LOOP;
  SELECT xmlelement(name foo) INTO type;
  RETURN type || sql || name;
END
$BODY$ LANGUAGE plpgsql
;

DROP FUNCTION IF EXISTS pg_temp.assert(int)
;

INSERT INTO public.order_log (order_id, event, occurred_at)
SELECT id, 'created', created_at FROM public.orders WHERE created_at >= CURRENT_DATE
ON CONFLICT (order_id, event) DO NOTHING
;

SELECT DISTINCT ON (u.id) u.id, u.d FROM unnest(a, b) AS u(id, d)
;

SELECT a,
       sum(b)      revenues,
       sum(c) costs
  FROM t
;

SELECT xmlforest(a AS costs, b AS number, c AS "date", d::text AS type) FROM t
;

alter sequence s restart with 1 cycle
;

alter table t add constraint c foreign key (a, b) references u (a, b) on delete cascade on update set null deferrable initially deferred
;

alter table t add primary key (id), add column x int, add constraint u1 check (x > 0) not valid
;

create constraint trigger ct after insert on t from r deferrable initially deferred for each row execute procedure f()
;

create domain d as int default 1 not null constraint pos check (value > 0) check (value < 100)
;

create extension if not exists pgcrypto with schema public version '1.3' cascade
;

create function g() returns trigger as $$ begin return new; end $$ language plpgsql
;

create or replace function public.add_user(p_name text, p_age int default 18, variadic tags text[] default '{}') returns table(id bigint, name text) language plpgsql security definer set search_path = public, pg_temp stable parallel safe cost 100 as $$
begin
  return query select 1, 'a';
end;
$$
;

create or replace view v (a, b) with (security_barrier) as select a, b from t where x = 1 with local check option
;

create policy p on t as permissive for select to r1, r2 using (a = 1) with check (b = 2)
;

create policy q on t -- the comment keeps this statement as written
  using (true)
;

create table c3 partition of p for values with (modulus 4, remainder 0)
;

create table x as select 1 with data
;

create trigger trg before insert or update on public.t for each row when (old.* is distinct from new.*) execute function f(1, 2)
;

create unique index concurrently if not exists idx_users_email on public.users using btree (lower(email), created_at desc) include (name) where deleted_at is null and active
;

drop index concurrently if exists i1, i2
;

drop table if exists a, b, c cascade
;

insert into t (a) values (1) on conflict do nothing
;

revoke grant option for select on t from r1 cascade
;

select a from t
left join
  (select join_key, bug_field from
    (select ss1.join_key, ss1.bug_field from
      (select f1 as join_key, 666 as bug_field from int4_tbl i1) ss1
    ) foo2
   left join
    (select unique2 as join_key from tenk1 i2) ss2
   using (join_key)
  ) foo3
using (join_key)
;

