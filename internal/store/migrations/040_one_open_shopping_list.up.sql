-- A household has one open shopping list at most, so there's no doubt which
-- list is being shopped from and ticked off: a list is changed, by updating
-- it from the plan, rather than made again. The lists open before this,
-- other than each household's latest, are closed as they are, without
-- putting anything in the pantry, as their shopping was done or dropped.
update shopping_lists
set complete_time = now(), update_time = now()
where complete_time is null
  and id not in (
    select distinct on (household_id) id
    from shopping_lists
    where complete_time is null
    order by household_id, start_date desc, create_time desc, id
  );

create unique index shopping_lists_one_open on shopping_lists (household_id) where complete_time is null;
