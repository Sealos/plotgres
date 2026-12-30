# Chart examples

<!--
title: Chart examples with SQL for PostgreSQL
description: Every chart type in Plotgres with a real question, its SQL or the steps in the query builder, the settings that matter, and four whole dashboards.
-->

You'll find an example of every chart type here, with its SQL or the steps in the [visual query builder](daily-use.md#visual-query-builder). All of them use the data of a small coffee and tea shop. The link below each picture opens the chart in the demo, where you can change it. The [four dashboards](#whole-dashboards) at the end combine these charts.

Plotgres includes the part in `[[ … ]]` only if its parameter has a value, for example from a dashboard filter. See [optional parts](daily-use.md#optional-parts). To run a query elsewhere, remove these parts and replace what is left in `{{ … }}` with a value. The queries work with PostgreSQL 14 and later.

For every setting, see the [YAML files of these questions and dashboards](https://github.com/Sealos/plotgres/tree/master/docs/examples/charts), which use the format of [Git sync](files.md).

## Changes over time

### Line chart

Use a line to see how a number develops, or to compare two periods.

![Line chart with revenue for the last 12 months and for the same months one year earlier. The newer line is higher all year.](images/charts/revenue-against-last-year-light.webp)

[Revenue against last year in the demo](https://plotgres.com/demo/?example=revenue-against-last-year)

```sql
WITH monthly AS (
  SELECT date_trunc('month', ordered_at) AS month, sum(total) AS revenue
  FROM orders
  JOIN customers ON customers.id = customer_id
  WHERE status <> 'cancelled'
    [[AND country = {{country}}]]
  GROUP BY date_trunc('month', ordered_at)
)
SELECT months.month::date, coalesce(this_year.revenue, 0) AS this_year, coalesce(last_year.revenue, 0) AS year_before
FROM generate_series(date_trunc('month', now()) - interval '12 months', date_trunc('month', now()) - interval '1 month', interval '1 month') AS months (month)
LEFT JOIN monthly AS this_year ON this_year.month = months.month
LEFT JOIN monthly AS last_year ON last_year.month = months.month - interval '1 year'
ORDER BY months.month
```

Each row has the revenue of a month and that of the same month a year earlier, so both lines share the same dates. Set `month` as the horizontal axis and the other two columns as values. The query leaves out the current month, which would look like a drop until it is over.

### Line chart with event markers

Daily numbers are noisy, and an average of 7 days makes the trend easier to see. [Event markers](daily-use.md#event-markers) show what happened on a particular day.

![Line chart with orders for each of the last 90 days and a calmer line with the average of 7 days. A dotted vertical line marks the day on which the shop got new packaging.](images/charts/orders-per-day-light.webp)

[Daily orders in the demo](https://plotgres.com/demo/?example=orders-per-day)

```sql
WITH days AS (
  SELECT day::date, count(orders.id) AS orders,
    avg(count(orders.id)) OVER (ORDER BY day ROWS 6 PRECEDING) AS average
  FROM generate_series(current_date - interval '96 days', current_date - interval '1 day', interval '1 day') AS day
  LEFT JOIN orders ON ordered_at >= day AND ordered_at < day + interval '1 day'
  GROUP BY day
)
SELECT day, orders, round(average, 1) AS average
FROM days
WHERE day >= current_date - 90
ORDER BY day
```

`generate_series` adds the days without orders. Otherwise the line would skip them and the average would be too high. The query starts six days early, so that the first average has seven days too.

The marker isn't part of the query. Add an event on the page **Event markers**, and it appears on every chart with a time axis in its folder and the folders inside. To hide events on a single chart, turn off **Event markers** in its settings. Most of the other examples do that.

### Stacked area chart

Stacked areas show how a total develops and what it is made of, such as orders by sales channel.

![Stacked area chart with orders per week for market, phone app, phone call and web shop. The largest area is the web shop.](images/charts/orders-by-channel-light.webp)

[Orders per week by channel in the demo](https://plotgres.com/demo/?example=orders-by-channel)

```sql
SELECT date_trunc('week', ordered_at)::date AS week, channel, count(*) AS orders
FROM orders
JOIN customers ON customers.id = customer_id
WHERE ordered_at >= date_trunc('week', now()) - interval '26 weeks'
  AND ordered_at < date_trunc('week', now())
  [[AND country = {{country}}]]
GROUP BY week, channel
ORDER BY week, channel
```

Choose `channel` under **Group by** and tick **Stacked**. Only the bottom area starts at zero, which makes the others hard to compare. If that matters more than the total, use lines instead.

### Stacked bar chart

Bars suit totals of whole periods. Here they show the revenue of each month by product category.

![Stacked bar chart with revenue for each month, divided into accessories, coffee and tea. The bar of the current month is pale, and a note says that the month is not over yet.](images/charts/revenue-by-category-light.webp)

[Revenue by category in the demo](https://plotgres.com/demo/?example=revenue-by-category)

You don't need SQL for this. In the visual query builder:

1. Start with `order_lines` and add the tables `orders` and `products`.
2. Add a filter: `status` is not `cancelled`.
3. Under **Summarize**, add a calculation, choose **New formula** and multiply `quantity` by `unit_price`. Plotgres sums it up.
4. Under **For each**, choose `ordered_at` by month, and then `category`.
5. Choose a bar chart, group by category and tick **Stacked**.

Plotgres draws the current month in a paler colour because it isn't over yet.

### Stacked bars from two columns

If the parts are in columns of their own, stack those. This chart shows whether the shop grows because of new customers or because more of them return.

![Stacked bar chart with the number of new and of returning customers for each month. Returning customers are the larger part.](images/charts/new-and-returning-customers-light.webp)

[New and returning customers in the demo](https://plotgres.com/demo/?example=new-and-returning-customers)

```sql
WITH months AS (
  SELECT DISTINCT customer_id, date_trunc('month', ordered_at)::date AS month
  FROM orders
  JOIN customers ON customers.id = customer_id
  WHERE status <> 'cancelled'
    [[AND country = {{country}}]]
), numbered AS (
  SELECT month, row_number() OVER (PARTITION BY customer_id ORDER BY month) AS nth
  FROM months
)
SELECT month, count(*) FILTER (WHERE nth = 1) AS new, count(*) FILTER (WHERE nth > 1) AS returning
FROM numbered
WHERE month >= date_trunc('month', now()) - interval '12 months'
GROUP BY month
ORDER BY month
```

Choose `new` and `returning` as values, leave **Group by** on **None** and tick **Stacked**. The query finds the first month of each customer in the whole table before it limits the result to this month and the 12 before it. The other way round, everyone would count as new in the first month.

### Bar chart with a target

Add a goal to see which months reached the target.

![Bar chart with revenue for each of the last 12 months. A dashed line steps from month to month and shows the target, which some of the bars reach.](images/charts/revenue-against-target-light.webp)

[Revenue against the target in the demo](https://plotgres.com/demo/?example=revenue-against-target)

```sql
SELECT targets.month, coalesce(sum(total), 0) AS revenue, targets.revenue AS target
FROM targets
LEFT JOIN orders ON status <> 'cancelled'
  AND ordered_at >= targets.month AND ordered_at < targets.month + interval '1 month'
WHERE targets.month >= date_trunc('month', now()) - interval '12 months'
  AND targets.month < date_trunc('month', now())
GROUP BY targets.month, targets.revenue
ORDER BY targets.month
```

Open **Goals and limits**, press **Add a goal** and set **Number of goal** to **From target**. The dashed line then follows the target of each month. The `LEFT JOIN` keeps months without any revenue.

### Lines for each group, with a limit

**Group by** draws a line for each carrier. The dashed line is a limit that stays the same.

![Line chart with the share of late parcels for four carriers. Postino is far above the dashed limit of 10 percent, and the others are mostly below it.](images/charts/late-parcels-light.webp)

[Late parcels in the demo](https://plotgres.com/demo/?example=late-parcels)

```sql
SELECT date_trunc('month', promised_at)::date AS month, carrier,
  round(100.0 * count(*) FILTER (WHERE arrived_at >= promised_at OR arrived_at IS NULL) / count(*), 1) AS late
FROM deliveries
WHERE promised_at >= date_trunc('month', now()) - interval '12 months'
  AND promised_at < date_trunc('month', now())
  [[AND carrier = {{carrier}}]]
GROUP BY month, carrier
ORDER BY month, carrier
```

Each parcel counts in the month for which it was promised. Those that still have time are left out, and those that never arrived count as late.

Choose `carrier` under **Group by**. Then open **Goals and limits**, press **Add a goal** and enter 10 as its value. A new [alert](daily-use.md#alerts) for this question suggests the same limit.

### Bars and a line with a second axis

Use a second axis for two related numbers with different units, such as visits and the conversion rate.

![Bar chart with visits to the web shop for each month, and a line for the conversion on a second axis. The left axis has the visits, the right one percentages between 0 and 2.](images/charts/visits-and-conversion-light.webp)

[Visits and conversion in the demo](https://plotgres.com/demo/?example=visits-and-conversion)

```sql
SELECT date_trunc('month', day)::date AS month, sum(visits) AS visits,
  round(100.0 * sum(payments) / nullif(sum(visits), 0), 2) AS conversion
FROM web_visits
WHERE day < date_trunc('month', now())
  [[AND device = {{device}}]]
GROUP BY month
ORDER BY month
```

Open **Lines and second axis**, and draw `conversion` as a line on the right axis. Give both axes a title. The [axes have different scales](daily-use.md#bars-and-lines-together-and-a-second-axis), so a point where the line meets a bar doesn't mean that the values are equal.

## Comparisons and shares

### Bar chart with names

If a bar chart compares one number between categories, Plotgres draws the bars horizontally, which leaves room for long names.

![Horizontal bars with the revenue of each product in the last 90 days, the largest first.](images/charts/revenue-by-product-light.webp)

[Revenue by product in the demo](https://plotgres.com/demo/?example=revenue-by-product)

```sql
SELECT products.name AS product, sum(quantity * unit_price) AS revenue
FROM order_lines
JOIN orders ON orders.id = order_id
JOIN products ON products.id = product_id
WHERE status <> 'cancelled'
  AND ordered_at >= {{period.start}} AND ordered_at < {{period.end}}
  [[AND category = {{category}}]]
GROUP BY products.id
ORDER BY revenue DESC
```

The bars have the order of the rows, so sort the query. `{{period.start}}` and `{{period.end}}` are the two ends of a single [period parameter](daily-use.md#periods), which people set to something like "last 90 days".

### Waterfall chart

A waterfall shows how a total comes about, with everything that adds to it and everything that takes away from it. This one starts with what people ordered in each category, and subtracts cancelled and returned orders.

![Waterfall chart that goes up in three steps for accessories, coffee and tea, and down in two small, striped steps for cancelled and returned orders. The last bar is what the shop keeps.](images/charts/sales-after-returns-light.webp)

[Sales after cancellations and returns in the demo](https://plotgres.com/demo/?example=sales-after-returns)

```sql
WITH sold AS (
  SELECT category, status, quantity * unit_price AS value
  FROM order_lines
  JOIN orders ON orders.id = order_id
  JOIN products ON products.id = product_id
  JOIN customers ON customers.id = customer_id
  WHERE ordered_at >= date_trunc('month', now()) - interval '3 months'
    AND ordered_at < date_trunc('month', now())
    [[AND country = {{country}}]]
)
SELECT step, amount
FROM (
  SELECT 1 AS place, category AS step, sum(value) AS amount FROM sold GROUP BY category
  UNION ALL
  SELECT 2, 'Cancelled', -sum(value) FROM sold WHERE status = 'cancelled'
  UNION ALL
  SELECT 3, 'Returned', -sum(value) FROM sold WHERE status = 'returned'
) AS steps
ORDER BY place, amount DESC
```

Each row is a step, and a negative number goes down. The steps have the order of the rows. Leave out a row for the total: with **Total at the end** ticked, Plotgres adds up the steps and draws the last bar. The other examples still count returned orders as revenue, so their numbers are higher.

### Pie chart

A pie shows the shares of a few parts. With more than five or six, bars are easier to read.

![Pie chart with the sales channels of the last 90 days. The web shop has more than half of the orders, and the phone app comes second.](images/charts/channel-share-light.webp)

[Where orders come from in the demo](https://plotgres.com/demo/?example=channel-share)

```sql
SELECT channel, count(*) AS orders
FROM orders
JOIN customers ON customers.id = customer_id
WHERE ordered_at >= now() - interval '90 days'
  [[AND country = {{country}}]]
GROUP BY channel
ORDER BY orders DESC
```

Plotgres works out the percentages, so the query only has to count. If there are more than eight slices, it draws the seven largest and adds up the others.

### Treemap

A treemap also shows what a total is made of, but has room for more parts than a pie, and for a second level. Here every category is a block with its products in it. The hand grinder alone brings in more than all the tea.

![Treemap with a block for each category, divided into its products. Accessories are the largest block, and the hand grinder is the largest area in it. Coffee comes second and tea last.](images/charts/revenue-by-category-and-product-light.webp)

[What our revenue is made of in the demo](https://plotgres.com/demo/?example=revenue-by-category-and-product)

In the visual query builder:

1. Follow the first three steps of the [stacked bar chart](#stacked-bar-chart), and add a filter: `ordered_at` is within the last 12 months.
2. Under **For each**, choose `category` and then `name` of `products`.
3. Choose **Treemap** as the chart, `category` under **Areas** and `name` under **Split by**.

The order of the rows doesn't matter, because Plotgres sorts the areas by size.

### Sunburst

A sunburst divides a total over two to four levels, from the middle outwards. Here the first ring has the sales channels, the second the countries in each channel, and the third what people there buy.

![Sunburst with three rings: sales channels in the middle, then countries, then product categories. The web shop takes up more than half of the circle, and Italy and Germany are its largest countries.](images/charts/revenue-by-channel-and-country-light.webp)

[Who buys what through which channel in the demo](https://plotgres.com/demo/?example=revenue-by-channel-and-country)

```sql
SELECT channel, country, category, sum(quantity * unit_price) AS revenue
FROM order_lines
JOIN orders ON orders.id = order_id
JOIN products ON products.id = product_id
JOIN customers ON customers.id = customer_id
WHERE status <> 'cancelled'
  AND ordered_at >= now() - interval '90 days'
  [[AND country = {{country}}]]
GROUP BY channel, country, category
ORDER BY revenue DESC
```

Return a row for each combination, with a column for every ring. Then choose `channel` under **First ring**, `country` under **Second ring** and `category` under **Third ring**. The outer arcs get thin quickly, so choose columns with only a few different values. If you want to compare sizes rather than see the levels, use a [treemap](#treemap).

### Pivot table

A pivot table breaks a number down by two columns. With shading it becomes a heat map, which here shows the busiest times of the week.

![Table with a row for each weekday and a column for every two hours of the day, shaded by the number of orders. Most orders are placed between 06:00 and 20:00, and there are more at the weekend.](images/charts/orders-by-weekday-and-hour-light.webp)

[Orders by weekday and hour in the demo](https://plotgres.com/demo/?example=orders-by-weekday-and-hour)

```sql
SELECT to_char(ordered_at, 'FMDay') AS weekday,
  to_char(floor(extract(hour FROM ordered_at) / 2) * 2, 'FM00') || ' h' AS hour,
  count(*) AS orders
FROM orders
JOIN customers ON customers.id = customer_id
WHERE ordered_at >= date_trunc('week', now()) - interval '26 weeks'
  AND ordered_at < date_trunc('week', now())
  [[AND country = {{country}}]]
GROUP BY extract(isodow FROM ordered_at), weekday, hour
ORDER BY extract(isodow FROM ordered_at), hour
```

Choose `weekday` under **Rows** and `hour` under **Columns**, and tick **Shade by value**. The query sorts by the number of the weekday, because by name the week would start with Friday.

### Scatter chart

Each row is a dot, so you can see how two numbers relate and which rows stand out. This chart has every customer with at least five orders in the last 12 months. Those at the top right spent a lot but haven't ordered for a while.

![Scatter chart with a dot for each customer. The horizontal axis has the days since the last order, the vertical one what the customer spent. Most dots are on the left, and a few customers have not ordered for months.](images/charts/quiet-customers-light.webp)

[Good customers who went quiet in the demo](https://plotgres.com/demo/?example=quiet-customers)

```sql
SELECT customers.name, CASE WHEN newsletter THEN 'With newsletter' ELSE 'Without newsletter' END AS newsletter,
  current_date - max(ordered_at)::date AS days_since_order, sum(total) AS spent
FROM customers
JOIN orders ON customer_id = customers.id
WHERE status <> 'cancelled' AND ordered_at >= now() - interval '12 months'
  [[AND country = {{country}}]]
GROUP BY customers.id
HAVING count(*) >= 5
ORDER BY days_since_order
```

Set `days_since_order` as the horizontal axis, `spent` as the value and `newsletter` as **Group by**, and give both axes a title. **Show as table** above the chart lists the customers with their names.

### Histogram

A histogram counts how many values fall into each range. This one shows what customers spend on an order, which the average alone doesn't tell you.

![Histogram of order values in groups of equal width. Most orders are small, and there are fewer and fewer towards the right.](images/charts/order-values-light.webp)

[What customers spend on an order in the demo](https://plotgres.com/demo/?example=order-values)

In the visual query builder:

1. Start with the table `orders`, and add a filter: `status` is not `cancelled`.
2. Choose **Add histogram** at the end of the panel.
3. Set **Values of** to `total`.

Plotgres chooses the width of the groups. To change it, set **Groups** in the panel. To write the SQL yourself, see [which columns it has to return](daily-use.md#histograms).

### Box plot

An average doesn't tell you that some parcels took ten days. In a box plot, the box is the middle half of the values, the line in it is the median, and the dots are outliers.

![Box plot with the delivery days of four carriers. Quickbird has the lowest median but outliers up to two weeks, and Postino has the highest median.](images/charts/delivery-days-by-carrier-light.webp)

[Delivery times by carrier in the demo](https://plotgres.com/demo/?example=delivery-days-by-carrier)

In the visual query builder:

1. Start with the table `deliveries`.
2. Choose **Add box plot** at the end of the panel.
3. Set **Values of** to `days` and **A box for each** to `carrier`.

If you'd rather write SQL, see [which columns it has to return](daily-use.md#box-plots).

## Single numbers

### KPI card

A KPI card shows one number, and how it changed.

![KPI card with the revenue of the last full month in large digits. Below it is the change since the month before, in euros and in percent.](images/charts/revenue-last-month-light.webp)

[Revenue in the last full month in the demo](https://plotgres.com/demo/?example=revenue-last-month)

```sql
SELECT coalesce(sum(total) FILTER (WHERE ordered_at >= date_trunc('month', now()) - interval '1 month'), 0) AS revenue,
  coalesce(sum(total) FILTER (WHERE ordered_at < date_trunc('month', now()) - interval '1 month'), 0) AS "the month before"
FROM orders
JOIN customers ON customers.id = customer_id
WHERE status <> 'cancelled'
  AND ordered_at >= date_trunc('month', now()) - interval '2 months'
  AND ordered_at < date_trunc('month', now())
  [[AND country = {{country}}]]
```

The query returns a single row. Choose the second column under **Compare with**. The card shows its name, so call it something like "the month before".

It also works without a comparison, for example to count what needs attention:

![KPI card with the number 3, for products whose stock ends before the supplier can deliver.](images/charts/products-to-order-light.webp)

[Products to order now in the demo](https://plotgres.com/demo/?example=products-to-order)

```sql
SELECT count(*) AS products
FROM stock
JOIN products ON products.id = product_id
JOIN (
  SELECT product_id, sum(quantity) / 30.0 AS per_day
  FROM order_lines
  JOIN orders ON orders.id = order_id
  WHERE status <> 'cancelled' AND ordered_at >= now() - interval '30 days'
  GROUP BY product_id
) AS sales USING (product_id)
WHERE on_hand / per_day < restock_days
  [[AND category = {{category}}]]
```

Add an [alert](daily-use.md#alerts) to get a message when the number is above 0.

### Gauge

A gauge shows a number on a fixed scale with coloured ranges, such as too few, fair and good. It works best for percentages and scores.

![Gauge from 0 to 100 percent with the share of parcels on time. It has a red, an orange and a green range, and a line marks the goal of 95 percent.](images/charts/on-time-light.webp)

[Parcels on time in the demo](https://plotgres.com/demo/?example=on-time)

```sql
SELECT round(100.0 * count(*) FILTER (WHERE arrived_at < promised_at) / nullif(count(*), 0), 1) AS on_time
FROM deliveries
WHERE promised_at >= now() - interval '30 days' AND promised_at < now()
  [[AND carrier = {{carrier}}]]
```

Set **Lowest** to 0 and **Highest** to 100. Add ranges that start at 0, 70 and 90, and a goal of 95.

## Steps and returning customers

### Funnel

A funnel shows how many are left after each step, here on the way from a visit to a payment.

![Funnel with four steps: visited the shop, filled a basket, went to the checkout and paid. Each has its number, and its share of the first step and of the step before.](images/charts/visit-to-payment-light.webp)

[From visit to payment in the demo](https://plotgres.com/demo/?example=visit-to-payment)

```sql
SELECT step, sum(count) AS visits
FROM web_visits
CROSS JOIN LATERAL (VALUES
  (1, 'Visited the shop', visits),
  (2, 'Filled a basket', baskets),
  (3, 'Went to the checkout', checkouts),
  (4, 'Paid', payments)
) AS steps (place, step, count)
WHERE day >= current_date - 30 AND day < current_date
  [[AND device = {{device}}]]
GROUP BY place, step
ORDER BY place
```

`web_visits` has a column for each step, and `LATERAL (VALUES …)` turns the columns into rows. If you store single events instead, there is [a query for that](daily-use.md#funnels). Sort the rows, because the funnel keeps their order.

### Retention

This chart groups customers by the month of their first order, and shows what percentage of each group (a cohort) ordered again in each later month.

![Table with a row for each month of the first order and a column for each month after it. The cells have percentages, and higher ones are darker.](images/charts/customer-retention-light.webp)

[Customers who order again in the demo](https://plotgres.com/demo/?example=customer-retention)

In the visual query builder:

1. Start with the table `orders`, and add a filter: `status` is not `cancelled`.
2. Choose **Show cohorts** at the end of the panel.
3. Set **Who** to `customer_id` and **When they came** to `ordered_at`.
4. Set **Each** to **month** and **How many** to 6.

[Retention (cohorts)](daily-use.md#retention-cohorts) explains how to read the table, and a [guide](guides/retention-cohorts.md) has the SQL for it.

### Sankey diagram

A Sankey diagram shows how much goes from where to where. This one follows customers through their first three orders, by the category they spent the most on. More than a third never order a second time.

![Sankey diagram in columns: the category of the first order, of the second and of the third. A wide band leads from each category to "No order", for customers who did not buy again.](images/charts/next-purchase-light.webp)

[What customers buy next in the demo](https://plotgres.com/demo/?example=next-purchase)

```sql
WITH categories AS (
  SELECT DISTINCT ON (order_id) order_id, category
  FROM order_lines
  JOIN products ON products.id = product_id
  GROUP BY order_id, category
  ORDER BY order_id, sum(quantity * unit_price) DESC, category
), numbered AS (
  SELECT category,
    row_number() OVER (PARTITION BY customer_id ORDER BY ordered_at, orders.id) AS nth,
    lead(category) OVER (PARTITION BY customer_id ORDER BY ordered_at, orders.id) AS next
  FROM orders
  JOIN categories ON order_id = orders.id
  JOIN customers ON customers.id = customer_id
  WHERE status <> 'cancelled'
    [[AND country = {{country}}]]
)
SELECT nth || '. ' || category AS bought,
  nth + 1 || '. ' || coalesce(next, 'No order') AS bought_next,
  count(*) AS customers
FROM numbered
WHERE nth <= 2
GROUP BY 1, 2
ORDER BY 1, 2
```

Each row is a flow. Choose `bought` under **From** and `bought_next` under **To**. The numbers before the names keep the coffee of a first order apart from that of a second. Without them, both would be the same name, and the flows would lead back to it.

## Maps

### Map of places

If your rows have coordinates, you can put them on a map. The size and the colour of the points can each show a number.

![Map of Europe with a point for each city. Larger points have more parcels, and darker ones longer delivery times. The points in Spain are among the darkest.](images/charts/parcels-by-city-light.webp)

[Where parcels take long in the demo](https://plotgres.com/demo/?example=parcels-by-city)

```sql
SELECT city, count(*) AS parcels, round(avg(days), 1) AS days, latitude, longitude
FROM deliveries
JOIN cities ON cities.name = city
WHERE arrived_at >= now() - interval '90 days'
  [[AND carrier = {{carrier}}]]
GROUP BY cities.name, city
ORDER BY parcels DESC
```

Plotgres recognizes the columns `latitude` and `longitude`. Choose `parcels` under **Size by** and `days` under **Colour by**. Under **Shown for a place**, choose what people see when they click a point. PostGIS columns [work too](daily-use.md#maps).

### Map of regions

This map colours countries by a number. It needs a column with their names or ISO codes, and one with the number.

![Map of Europe in which six countries are coloured by revenue. Germany and Italy are the darkest.](images/charts/revenue-by-country-light.webp)

[Where revenue comes from in the demo](https://plotgres.com/demo/?example=revenue-by-country)

In the visual query builder:

1. Start with the table `orders` and add `customers`.
2. Add a filter: `status` is not `cancelled`.
3. Under **Summarize**, add the sum of `total`, and under **For each**, choose `country`.
4. Choose **Regions** as the chart.

Large countries stand out even if their numbers are small. If you want to rank countries, use bars.

## Tables

Use a table when people need the individual rows. This one estimates how many days are left to reorder each product, based on the sales of the last 30 days, and starts with the most urgent.

![Table with twelve products, their stock, how many are sold per day and how many days are left to order. Three products are red because the stock ends before the supplier can deliver.](images/charts/stock-that-runs-out-light.webp)

[Stock that runs out in the demo](https://plotgres.com/demo/?example=stock-that-runs-out)

```sql
WITH sales AS (
  SELECT product_id, sum(quantity) / 30.0 AS per_day
  FROM order_lines
  JOIN orders ON orders.id = order_id
  WHERE status <> 'cancelled' AND ordered_at >= now() - interval '30 days'
  GROUP BY product_id
)
SELECT name AS product, floor(on_hand / per_day)::int - restock_days AS days_to_order,
  on_hand, round(per_day, 1) AS sold_per_day, floor(on_hand / per_day) AS days_left, restock_days
FROM stock
JOIN products ON products.id = product_id
JOIN sales USING (product_id)
WHERE true
  [[AND category = {{category}}]]
ORDER BY days_to_order
```

In the settings of the table, you can give each column a heading. `days_to_order` also has two colour rules: red if the value is less than 0, and orange if it is less than 7. The first rule that matches applies.

## Whole dashboards

These dashboards combine the charts above and add filters.

### Sales overview

![Dashboard with the revenue of the last month, revenue against last year and against the target, and a pie chart with the sales channels.](images/charts/sales-overview-light.webp)

[Sales overview in the demo](https://plotgres.com/demo/?example=sales-overview)

Shows how revenue compares with last year and with the target, what cancellations and returns cost, which channels the orders come from, when people order, and where they leave the web shop. **Country** filters most of the charts about orders, and **Device** those about visits.

### Products and stock

![Dashboard with the number of products to order now, the best sellers, and a table of the stock with the most urgent products in red.](images/charts/products-and-stock-light.webp)

[Products and stock in the demo](https://plotgres.com/demo/?example=products-and-stock)

For whoever orders new stock. The KPI card shows how many products need ordering now, and the table lists them by urgency. **Category** filters every card. **Period** only changes the chart with the revenue by product.

### Customers and retention

![Dashboard with new and returning customers by month, a scatter chart of customers who went quiet, and a retention table.](images/charts/customers-and-retention-light.webp)

[Customers and retention in the demo](https://plotgres.com/demo/?example=customers-and-retention)

Shows how many customers come back, what they buy next, which channels they use, and who spent a lot but hasn't ordered recently. Filter by **Country** to compare retention between countries.

### Delivery

![Dashboard with a gauge for parcels on time, the share of late parcels by carrier, delivery times as a box plot, and a map of cities.](images/charts/delivery-light.webp)

[Delivery in the demo](https://plotgres.com/demo/?example=delivery)

Useful before you talk to a carrier. Choose one in the filter to see how often it was late, how much its delivery times vary and in which cities it is slow.
