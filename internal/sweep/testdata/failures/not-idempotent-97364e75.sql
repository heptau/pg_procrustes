select 1 from (unnest(array[1, (select sum(f1) from int4_tbl)]) as u(b)
               right join (values (1)) as v(b) using (b)
               full join int8_tbl i8 on true) as j,
  length(j::text) f;
