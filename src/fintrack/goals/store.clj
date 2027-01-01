(ns fintrack.goals.store
  "Keeps the plans in PostgreSQL. Every statement starts with the owner: none
   can reach the data of someone else."
  (:require
   [borba.railway :as railway]
   [fintrack.calendar :as calendar]
   [fintrack.goals.check :as check]
   [fintrack.goals.goal :as goal]
   [fintrack.result :as result]
   [fintrack.service.database :as database]))

(defn- change-one!
  "Runs a statement about one line, which must be there."
  [transaction statement]
  (when (zero? (database/execute! transaction statement))
    (railway/failure :not-found)))

;; Goals

(def ^:private goal-columns
  "id, name, kind, target_cents, saved_cents, monthly_cents, deadline,
   created_on")

(defn- goal-of
  [line]
  (update line :deadline #(some-> % calendar/month-of)))

(def ^:private plan-of
  "What a person writes about a goal."
  (juxt :name :kind :target-cents :saved-cents :monthly-cents :deadline))

(defn- goals-in
  [transaction owner]
  (mapv goal-of
        (database/rows transaction
                       [(str "SELECT " goal-columns " FROM goals
                              WHERE owner_id = $1 ORDER BY created_on, id")
                        owner])))

(defn- goal-in
  "Returns a goal, or the failure."
  [transaction
   owner
   id]
  (if-let [line (database/row transaction
                              [(str "SELECT " goal-columns " FROM goals
                                     WHERE owner_id = $1 AND id = $2")
                               owner
                               id])]
    (goal-of line)
    (railway/failure :not-found)))

(defn- requested-goal
  "Returns the goal that an earlier request with the same name recorded, or
   nil."
  [transaction
   owner
   request-key]
  (some-> (when request-key
            (database/row transaction
                          [(str "SELECT " goal-columns " FROM goals
                                 WHERE owner_id = $1 AND request_id = $2")
                           owner
                           request-key]))
          goal-of))

(defn- insert-goal!
  "Records a goal and returns its identifier."
  [transaction
   owner
   request-key
   written]
  (database/value transaction
                  (into ["INSERT INTO goals
                            (owner_id, request_id, created_on, name, kind,
                             target_cents, saved_cents, monthly_cents,
                             deadline)
                          VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
                          RETURNING id"
                         owner
                         request-key
                         (:created-on written)]
                        (plan-of written))))

(defn- replace-goal!
  [transaction
   owner
   id
   written]
  (change-one! transaction
               (into ["UPDATE goals
                       SET name = $3, kind = $4, target_cents = $5,
                         saved_cents = $6, monthly_cents = $7, deadline = $8
                       WHERE owner_id = $1 AND id = $2"
                      owner
                      id]
                     (plan-of written))))

(defn goals
  "Returns every goal of the owner, the oldest first.
   - database: the database
   - owner: who they belong to"
  [database owner]
  (database/reading database #(goals-in % owner)))

(defn create!
  "Records a goal and returns it. A repeated request gives what the first one
   recorded.
   - database: the database
   - owner: who it belongs to
   - request-key: the name of the request, when the caller can repeat it, or nil
   - written: the goal, with the day when it starts"
  [database
   owner
   request-key
   written]
  (database/change!
   database
   owner
   (fn [transaction]
     (if-let [recorded (requested-goal transaction owner request-key)]
       (if (= (plan-of recorded) (plan-of written))
         recorded
         (railway/failure :already-sent))
       (result/attempt
        [_ (goal/check-deadline (calendar/month-of (:created-on written))
                                nil
                                written)]
         (assoc written
                :id (insert-goal! transaction owner request-key written)))))))

(defn update!
  "Replaces the content of a goal. It is refused when the saved amount is not
   the one that the person saw: the change would undo a contribution.
   - database: the database
   - owner: who it belongs to
   - id: the identifier of the goal
   - current: the month when the change is made
   - written: the new content, with the :seen-saved-cents, which may be nil"
  [database
   owner
   id
   current
   written]
  (database/change!
   database
   owner
   (fn [transaction]
     (let [seen (:seen-saved-cents written)]
       (result/attempt
        [recorded (goal-in transaction owner id)
         _        (when (and seen (not= seen (:saved-cents recorded)))
                    (railway/failure :goal-changed))
         _        (goal/check-deadline current recorded written)]
         (replace-goal! transaction owner id written))))))

(defn delete!
  "Removes a goal with its contributions.
   - database: the database
   - owner: who it belongs to
   - id: the identifier of the goal"
  [database
   owner
   id]
  (database/change!
   database
   owner
   #(change-one! % ["DELETE FROM goals WHERE owner_id = $1 AND id = $2"
                    owner
                    id])))

;; Contributions

(defn contributions
  "Returns the money put in a goal, the latest first, or the failure.
   - database: the database
   - owner: who it belongs to
   - goal-id: the identifier of the goal"
  [database
   owner
   goal-id]
  (database/reading
   database
   (fn [transaction]
     (result/attempt [_ (goal-in transaction owner goal-id)]
       (database/rows transaction
                      ["SELECT id, goal_id, amount_cents, made_on AS date
                        FROM contributions
                        WHERE owner_id = $1 AND goal_id = $2
                        ORDER BY made_on DESC, id"
                       owner
                       goal-id])))))

(defn received-in
  "Returns what each goal received in a month, as a map from its identifier. The
   goals that received nothing are not there.
   - database: the database
   - owner: who they belong to
   - month: the month"
  [database
   owner
   month]
  (into {}
        (map (juxt :goal-id :received-cents))
        (database/reading
         database
         #(database/rows %
                         ["SELECT goal_id,
                             sum(amount_cents)::bigint AS received_cents
                           FROM contributions
                           WHERE owner_id = $1 AND made_on BETWEEN $2 AND $3
                           GROUP BY goal_id"
                          owner
                          (calendar/first-day month)
                          (calendar/last-day month)]))))

(defn- insert-contributions!
  [transaction
   owner
   items]
  (database/execute! transaction
                     ["INSERT INTO contributions
                         (owner_id, goal_id, id, amount_cents, made_on)
                       SELECT $1, * FROM unnest($2::uuid[], $3::uuid[],
                                                $4::bigint[], $5::date[])"
                      owner
                      (mapv :goal-id items)
                      (mapv :id items)
                      (mapv :amount-cents items)
                      (mapv :date items)]))

(defn- recorded?
  [transaction
   owner
   {:keys [id goal-id]}]
  (database/value transaction
                  ["SELECT EXISTS (SELECT FROM contributions
                                   WHERE owner_id = $1 AND goal_id = $2
                                     AND id = $3)"
                   owner
                   goal-id
                   id]))

(defn contribute!
  "Adds to a goal what it still takes of an amount. Repeating it changes
   nothing.
   - database: the database
   - owner: who it belongs to
   - contribution: the contribution"
  [database
   owner
   contribution]
  (database/change!
   database
   owner
   (fn [transaction]
     (let [{:keys [goal-id amount-cents]} contribution]
       (result/attempt [recorded (goal-in transaction owner goal-id)]
         (when-not (recorded? transaction owner contribution)
           (result/attempt [accepted (goal/accept recorded amount-cents)]
             (insert-contributions!
              transaction
              owner
              [(assoc contribution :amount-cents accepted)])
             (change-one! transaction
                          ["UPDATE goals SET saved_cents = saved_cents + $3
                            WHERE owner_id = $1 AND id = $2"
                           owner
                           goal-id
                           accepted]))))))))

(defn delete-contribution!
  "Removes a contribution, and its money from the goal. It stops at zero: the
   person may have lowered the saved amount by hand.
   - database: the database
   - owner: who it belongs to
   - goal-id: the identifier of the goal
   - id: the identifier of the contribution"
  [database
   owner
   goal-id
   id]
  (database/change!
   database
   owner
   (fn [transaction]
     (if-let [amount (database/value transaction
                                     ["DELETE FROM contributions
                                       WHERE owner_id = $1 AND goal_id = $2
                                         AND id = $3
                                       RETURNING amount_cents"
                                      owner
                                      goal-id
                                      id])]
       (change-one! transaction
                    ["UPDATE goals
                      SET saved_cents = greatest(saved_cents - $3, 0)
                      WHERE owner_id = $1 AND id = $2"
                     owner
                     goal-id
                     amount])
       (railway/failure :not-found)))))

;; Budgets

(defn- budget-of
  [line]
  (update line :month calendar/month-of))

(defn- budgets-in
  [transaction owner]
  (mapv budget-of
        (database/rows transaction
                       ["SELECT month, category, limit_cents FROM budgets
                         WHERE owner_id = $1 ORDER BY month, category"
                        owner])))

(defn budgets
  "Returns the budgets of every month.
   - database: the database
   - owner: who they belong to"
  [database owner]
  (database/reading database #(budgets-in % owner)))

(defn budgets-of-month
  "Returns the budgets of a month.
   - database: the database
   - owner: who they belong to
   - month: the month"
  [database
   owner
   month]
  (mapv budget-of
        (database/reading
         database
         #(database/rows %
                         ["SELECT month, category, limit_cents FROM budgets
                           WHERE owner_id = $1 AND month = $2
                           ORDER BY category"
                          owner
                          month]))))

(defn- insert-budgets!
  "Records budgets. The last text tells what to do with one that is already
   there."
  [transaction
   owner
   items
   on-conflict]
  (database/execute! transaction
                     [(str "INSERT INTO budgets
                              (owner_id, month, category, limit_cents)
                            SELECT $1, * FROM unnest($2::date[], $3::text[],
                                                     $4::bigint[]) "
                           on-conflict)
                      owner
                      (mapv :month items)
                      (mapv :category items)
                      (mapv :limit-cents items)]))

(defn- replace-budgets!
  "Records budgets, each one in the place of the budget with the same month and
   category. A statement cannot change the same line twice, so only the last one
   of each place goes."
  [transaction
   owner
   items]
  (insert-budgets! transaction
                   owner
                   (vals (into {} (map (juxt (juxt :month :category) identity))
                               items))
                   "ON CONFLICT (owner_id, month, category)
                    DO UPDATE SET limit_cents = excluded.limit_cents"))

(defn set-budget!
  "Records a budget. A limit of zero removes it.
   - database: the database
   - owner: who it belongs to
   - budget: the budget"
  [database
   owner
   budget]
  (database/change!
   database
   owner
   (fn [transaction]
     (let [{:keys [month category limit-cents]} budget]
       (if (zero? limit-cents)
         (database/execute! transaction
                            ["DELETE FROM budgets
                              WHERE owner_id = $1 AND month = $2
                                AND category = $3"
                             owner
                             month
                             category])
         (replace-budgets! transaction owner [budget]))))))

(defn copy-budgets!
  "Gives a month the limits of the last month before it that has any. A limit
   that the month already has stays as it is.
   - database: the database
   - owner: who they belong to
   - month: the month that receives the limits
   - categories: the categories that may still have a budget"
  [database
   owner
   month
   categories]
  (database/change!
   database
   owner
   (fn [transaction]
     (when (zero? (database/execute!
                   transaction
                   ["INSERT INTO budgets
                       (owner_id, month, category, limit_cents)
                     SELECT owner_id, $2, category, limit_cents FROM budgets
                     WHERE owner_id = $1 AND category = ANY($3)
                       AND month = (SELECT max(month) FROM budgets
                                    WHERE owner_id = $1 AND month < $2)
                     ON CONFLICT (owner_id, month, category) DO NOTHING"
                    owner
                    month
                    (vec categories)]))
       (railway/failure :nothing-to-copy)))))

;; Everything at once

(defn- import-goal!
  "Records a goal, or puts it in the place of the first one with the same name,
   and returns the ones that the next goals may still replace."
  [transaction
   owner
   replaceable
   written]
  (if-let [[id & others] (seq (replaceable (:name written)))]
    (do (replace-goal! transaction owner id written)
        (assoc replaceable (:name written) others))
    (do (insert-goal! transaction owner nil written)
        replaceable)))

(defn import-all!
  "Records goals and budgets, all of them or none. A goal replaces the one with
   the same name; the ones that share a name replace each other in order, the
   oldest first.
   - database: the database
   - owner: who they belong to
   - content: the :goals and the :budgets"
  [database
   owner
   content]
  (database/change!
   database
   owner
   (fn [transaction]
     (let [recorded (group-by :name (goals-in transaction owner))]
       (reduce #(import-goal! transaction owner %1 %2)
               (update-vals recorded #(map :id %))
               (:goals content))
       (replace-budgets! transaction owner (:budgets content))))))

(defn backup
  "Returns everything that the owner has, as of a single moment.
   - database: the database
   - owner: who it belongs to"
  [database owner]
  (database/reading
   database
   (fn [transaction]
     {:goals         (goals-in transaction owner)
      :contributions (database/rows transaction
                                    ["SELECT id, goal_id, amount_cents,
                                        made_on AS date
                                      FROM contributions
                                      WHERE owner_id = $1
                                      ORDER BY made_on, id"
                                     owner])
      :budgets       (budgets-in transaction owner)})))

(defn- restore-goals!
  [transaction
   owner
   items]
  (database/execute! transaction
                     ["INSERT INTO goals
                         (owner_id, id, created_on, name, kind, target_cents,
                          saved_cents, monthly_cents, deadline)
                       SELECT $1, * FROM unnest($2::uuid[], $3::date[],
                                                $4::text[], $5::text[],
                                                $6::bigint[], $7::bigint[],
                                                $8::bigint[], $9::date[])"
                      owner
                      (mapv :id items)
                      (mapv :created-on items)
                      (mapv :name items)
                      (mapv :kind items)
                      (mapv :target-cents items)
                      (mapv :saved-cents items)
                      (mapv :monthly-cents items)
                      (mapv :deadline items)]))

(defn- restoring
  "Records a list of a backup. A repeated key is the only thing that the check
   of the items lets through."
  [list-name action]
  (database/when-unique (check/invalid [list-name]) action))

(defn- replace-all
  [owner content]
  (fn [transaction]
    (doseq [table ["goals" "budgets"]]
      (database/execute! transaction
                         [(str "DELETE FROM " table " WHERE owner_id = $1")
                          owner]))
    (result/attempt
     [_ (restoring "goals"
                   #(restore-goals! transaction owner (:goals content)))
      _ (restoring "contributions"
                   #(insert-contributions! transaction
                                           owner
                                           (:contributions content)))]
      (restoring "budgets"
                 #(insert-budgets! transaction owner (:budgets content) "")))))

(defn restore!
  "Replaces everything that the owner has.
   - database: the database
   - owner: who it belongs to
   - content: a backup"
  [database
   owner
   content]
  (database/change! database owner (replace-all owner content)))

(defn try-restore
  "Finds out whether a backup can be restored, and changes nothing.
   - database: the database
   - owner: who it belongs to
   - content: a backup"
  [database
   owner
   content]
  (database/try-change database owner (replace-all owner content)))
