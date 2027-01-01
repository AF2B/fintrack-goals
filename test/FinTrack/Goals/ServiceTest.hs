module FinTrack.Goals.ServiceTest (tests) where

import Data.Aeson (Value (..), encode, object, toJSON, (.=))
import Data.Aeson.Types (Pair)
import Data.ByteString.Lazy.Char8 qualified as LazyBytes
import Data.List (sort)
import Data.Map.Strict qualified as Map
import Data.Proxy (Proxy (..))
import Data.Text (Text)
import Data.Text qualified as Text
import Data.Text.Encoding (encodeUtf8)
import Data.UUID.Types qualified as Uuid
import FinTrack.Calendar qualified as Calendar
import FinTrack.Category (Builtin (..), Category (..), infoOf)
import FinTrack.Goals.Api (Api, Dependencies (..), api)
import FinTrack.Goals.Budget (KnownCategory (..))
import FinTrack.Goals.Ledger (Ledger (..))
import FinTrack.Money qualified as Money
import FinTrack.Service.Database (Database)
import FinTrack.Service.Http (application)
import FinTrack.Service.Http.Action qualified as Action
import FinTrack.Service.Identifier qualified as Identifier
import FinTrack.Service.Problem qualified as Problem
import FinTrack.Service.Testing
import Test.Tasty (TestTree, testGroup)
import Test.Tasty.HUnit (Assertion, assertBool, testCase, (@?=))

-- | Every test is about somebody new, so that they can run together.
tests :: Database -> IO TestTree
tests database = do
  service <- quietService
  let today = maybe (fail "the day of the tests") pure (Calendar.parseDate "2026-04-15")
      whole = application service (Proxy @Api) (api Dependencies{database, ledger, today})
      check name scenario = testCase name (newPerson whole >>= scenario)
  pure $
    testGroup
      "service"
      [ check "a goal is created, changed and removed" goalLife
      , check "an edit keeps the contribution that it did not see" unseenContribution
      , check "what is not valid is told by name" invalidGoals
      , check "a repeated request creates one goal" repeatedRequest
      , check "contributions are listed and taken back" contributionsLife
      , check "a repeated contribution counts once" repeatedContribution
      , check "a contribution is taken from what the month asks for" leftThisMonth
      , check "a budget is set, compared and removed" budgetLife
      , check "budgets are copied from the last month that has any" copiedBudgets
      , check "budgets that are not valid" invalidBudgets
      , check "usual spending comes from the months before" usualSpending
      , check "an exported file can be imported" exportedFile
      , check "goals with the same name stay apart" sameNames
      , check "a backup brings everything back" wholeBackup
      , check "a refused backup changes nothing" refusedBackup
      , check "a backup may be larger than any other file" largeBackup
      ]

-- | Spends the same in every month, and does not answer about one of them.
ledger :: Ledger
ledger =
  Ledger
    { categories = \_ -> pure [KnownCategory{info = infoOf one, isRemoved = False} | one <- [Leisure, Other]]
    , spending = \_ month ->
        if Calendar.renderMonth month == brokenMonth
          then Action.refuse Problem.unavailable
          else pure (Map.fromList [(Builtin Other, Money.cents 9_000)])
    }

brokenMonth :: Text
brokenMonth = "2026-12"

goalLife :: Person -> Assertion
goalLife person = do
  expect 201 (post person "/goals" (goal 100_000 20_000 (Just "2026-06") []))
  fieldsOf (post person "/goals" (goal 100_000 0 (Just "2026-03") [])) >>= (@?= (422, ["deadline"]))
  fieldsOf (post person "/goals" (goal 0 0 Nothing [])) >>= (@?= (422, ["target_cents"]))
  goals <- jsonOf (get person "/goals")
  goals ./ "summary.count" @?= Number 1
  goals ./ "goals.0.name" @?= "Viagem"
  goals ./ "goals.0.status" @?= "attention"
  goals ./ "goals.0.created_on" @?= "2026-04-15"
  path <- firstGoal person
  expect 204 (put person path (goal 50_000 20_000 Nothing []))
  after <- jsonOf (get person "/goals")
  after ./ "goals.0.status" @?= "in_progress"
  after ./ "goals.0.deadline" @?= Null
  stranger <- newPerson person.application
  expect 404 (put stranger path (goal 1 0 Nothing []))
  expect 404 (delete stranger path)
  expect 204 (delete person path)
  expect 404 (delete person path)
  savedOf person >>= (@?= Null)

unseenContribution :: Person -> Assertion
unseenContribution person = do
  expect 201 (post person "/goals" (goal 1_000 100 Nothing []))
  path <- firstGoal person
  expect 204 (contribute person path 50)
  codeOf (put person path (goal 2_000 100 Nothing ["seen_saved_cents" .= (100 :: Int)]))
    >>= (@?= (409, Just "goal_changed"))
  savedOf person >>= (@?= Number 150)
  expect 204 (put person path (goal 2_000 150 Nothing ["seen_saved_cents" .= (150 :: Int)]))
  expect 204 (put person path (goal 2_000 0 Nothing []))
  savedOf person >>= (@?= Number 0)

invalidGoals :: Person -> Assertion
invalidGoals person = do
  fieldsOf (post person "/goals" (object ["name" .= ("a\0b" :: Text)]))
    >>= (@?= (422, ["name", "kind", "target_cents"]))
  codeOf (post person "/goals" (object ["name" .= ("a" :: Text), "unknown" .= True]))
    >>= (@?= (400, Just "invalid_request"))
  codeOf (post person "/goals" (object ["kind" .= ("x" :: Text)]))
    >>= (@?= (400, Just "invalid_request"))

repeatedRequest :: Person -> Assertion
repeatedRequest person = do
  key <- Uuid.toText <$> Identifier.new
  first <- once key content
  again <- once key content
  (again.status, again.body) @?= (201, first.body)
  codeOf (once key (goal 2_000 0 (Just "2026-12") [])) >>= (@?= (409, Just "already_sent"))
  codeOf (once key (goal 1_000 0 Nothing [])) >>= (@?= (409, Just "already_sent"))
  expect 400 (once "x" content)
  other <- Uuid.toText <$> Identifier.new
  expect 201 (once other content)
  stranger <- newPerson person.application
  expect 201 (onceAs stranger key content)
  goals <- jsonOf (get person "/goals")
  goals ./ "summary.count" @?= Number 2
 where
  content = goal 1_000 0 (Just "2026-12") []
  once = onceAs person
  onceAs somebody key body = send somebody "POST" "/goals" [("Idempotency-Key", encodeUtf8 key)] (encode body)

contributionsLife :: Person -> Assertion
contributionsLife person = do
  expect 201 (post person "/goals" (goal 1_000 100 Nothing []))
  path <- firstGoal person
  let list = jsonOf (get person (path <> "/contributions"))
  list >>= (@?= toJSON ([] :: [Value]))
  first <- newContribution path
  second <- newContribution path
  expect 204 (put person first (amount 400))
  expect 204 (put person second (amount 9_999))
  listed <- list
  sort [listed ./ "0.amount_cents", listed ./ "1.amount_cents"] @?= [Number 400, Number 500]
  listed ./ "0.date" @?= "2026-04-15"
  stranger <- newPerson person.application
  expect 404 (get stranger (path <> "/contributions"))
  expect 404 (delete stranger first)
  expect 204 (delete person second)
  expect 404 (delete person second)
  savedOf person >>= (@?= Number 500)
  expect 204 (put person path (goal 1_000 50 Nothing []))
  expect 204 (delete person first)
  savedOf person >>= (@?= Number 0)
  list >>= (@?= toJSON ([] :: [Value]))

repeatedContribution :: Person -> Assertion
repeatedContribution person = do
  expect 201 (post person "/goals" (goal 1_000 0 Nothing []))
  path <- firstGoal person
  first <- newContribution path
  expect 204 (put person first (amount 400))
  expect 204 (put person first (amount 400))
  savedOf person >>= (@?= Number 400)
  fieldsOf (contribute person path 0) >>= (@?= (422, ["amount_cents"]))
  expect 204 (contribute person path 9_999)
  goals <- jsonOf (get person "/goals")
  (goals ./ "goals.0.status", goals ./ "summary.saved_cents") @?= ("completed", Number 1_000)
  codeOf (contribute person path 1) >>= (@?= (409, Just "goal_completed"))
  expect 404 (put person (path <> "/contributions/" <> Uuid.toText Uuid.nil) (amount 1))
  stranger <- newPerson person.application
  expect 404 (put stranger first (amount 1))

leftThisMonth :: Person -> Assertion
leftThisMonth person = do
  expect 201 (post person "/goals" (goal 10_000 0 Nothing ["monthly_cents" .= (300 :: Int)]))
  left >>= (@?= Number 300)
  path <- firstGoal person
  expect 204 (contribute person path 100)
  expect 204 (contribute person path 50)
  left >>= (@?= Number 150)
  expect 204 (contribute person path 400)
  left >>= (@?= Number 0)
 where
  left = (./ "summary.left_this_month_cents") <$> jsonOf (get person "/goals")

budgetLife :: Person -> Assertion
budgetLife person = do
  statusIn "2026-04" >>= (@?= "none")
  setLimit person "2026-04/outro" 10_000
  statusIn "2026-04" >>= (@?= "warning")
  setLimit person "2026-04/outro" 5_000
  statusIn "2026-04" >>= (@?= "over")
  statusIn "2026-05" >>= (@?= "none")
  setLimit person "2026-04/outro" 0
  statusIn "2026-04" >>= (@?= "none")
 where
  statusIn month = (./ "budgets.1.status") <$> jsonOf (get person ("/budgets/" <> month))

copiedBudgets :: Person -> Assertion
copiedBudgets person = do
  copyTo "2026-04" >>= (@?= (409, Just "nothing_to_copy"))
  setLimit person "2026-01/outro" 100
  setLimit person "2026-02/outro" 200
  setLimit person "2026-02/lazer" 300
  setLimit person "2026-04/lazer" 400
  setLimit person "2026-05/outro" 500
  copyTo "2026-04" >>= (@?= (204, Nothing))
  limitsIn person "2026-04" >>= (@?= [Number 400, Number 200])
  limitsIn person "2026-02" >>= (@?= [Number 300, Number 200])
  limitsIn person "2026-05" >>= (@?= [Number 0, Number 500])
  copyTo "2026-04" >>= (@?= (409, Just "nothing_to_copy"))
  copyTo "x" >>= (@?= (404, Just "not_found"))
 where
  copyTo month = codeOf (send person "POST" ("/budgets/" <> month <> "/copy") [] "")

invalidBudgets :: Person -> Assertion
invalidBudgets person = do
  fieldsOf (put person "/budgets/2026-04/outro" (limit (-1))) >>= (@?= (422, ["limit_cents"]))
  fieldsOf (put person unknown (limit 1)) >>= (@?= (422, ["category"]))
  expect 204 (put person unknown (limit 0))
  expect 404 (put person "/budgets/2026-04/x" (limit 1))
  expect 404 (get person "/budgets/x")
  expect 503 (get person ("/budgets/" <> brokenMonth))
 where
  unknown = "/budgets/2026-04/custom-0199a000-0000-7000-8000-000000000000"

usualSpending :: Person -> Assertion
usualSpending person = do
  usual <- jsonOf (get person "/budgets/2026-04/usual")
  usual
    @?= object
      [ "months" .= (3 :: Int)
      , "categories" .= [object ["category" .= ("outro" :: Text), "average_cents" .= (9_000 :: Int)]]
      ]
  expect 200 (get person "/budgets/1900-01/usual")
  expect 404 (get person "/budgets/x/usual")
  expect 503 (get person "/budgets/2027-01/usual")

exportedFile :: Person -> Assertion
exportedFile person = do
  expect 201 (post person "/goals" (goal 1_000 100 (Just "2026-12") []))
  setLimit person "2026-04/outro" 5_000
  reply <- get person "/goals/file"
  lookup "Content-Disposition" reply.headers @?= Just "attachment; filename=\"metas.xlsx\""
  other <- newPerson person.application
  expect 201 (post other "/goals" (goal 9_999 0 Nothing []))
  expect 204 (sendFile other "POST" "/goals/file" reply.body)
  expect 204 (sendFile other "POST" "/goals/file" reply.body)
  goals <- jsonOf (get other "/goals")
  (goals ./ "summary.count", goals ./ "goals.0.saved_cents") @?= (Number 1, Number 100)
  limitsIn other "2026-04" >>= (@?= [Number 0, Number 5_000])
  refused <- sendFile other "POST" "/goals/file" "x"
  refused.status @?= 422
  assertBool
    "it tells what is wrong with the file"
    ("nenhuma aba" `Text.isInfixOf` Text.pack (LazyBytes.unpack refused.body))

sameNames :: Person -> Assertion
sameNames person = do
  expect 201 (post person "/goals" (goal 1_000 100 Nothing []))
  expect 201 (post person "/goals" (goal 2_000 200 Nothing []))
  before <- jsonOf (get person "/goals") :: IO Value
  file <- bodyOf (get person "/goals/file")
  expect 204 (sendFile person "POST" "/goals/file" file)
  jsonOf (get person "/goals") >>= (@?= before)
  other <- newPerson person.application
  expect 204 (sendFile other "POST" "/goals/file" file)
  goals <- jsonOf (get other "/goals")
  goals ./ "summary.count" @?= Number 2

wholeBackup :: Person -> Assertion
wholeBackup person = do
  expect 201 (post person "/goals" (goal 1_000 0 (Just "2026-12") []))
  path <- firstGoal person
  contribution <- newContribution path
  expect 204 (put person contribution (amount 400))
  setLimit person "2026-04/outro" 5_000
  backup <- jsonOf (get person "/backup") :: IO Value
  other <- newPerson person.application
  expect 204 (put other "/backup?dry_run=true" backup)
  savedOf other >>= (@?= Null)
  expect 204 (put other "/backup" backup)
  jsonOf (get other "/backup") >>= (@?= backup)
  expect 204 (put other contribution (amount 400))
  savedOf other >>= (@?= Number 400)

refusedBackup :: Person -> Assertion
refusedBackup person = do
  setLimit person "2026-04/outro" 5_000
  backup <- jsonOf (get person "/backup")
  let budget = backup ./ "budgets.0"
      twice = object ["budgets" .= [budget, budget]]
  fieldsOf (put person "/backup" twice) >>= (@?= (422, ["budgets"]))
  expect 400 (put person "/backup?dry_run=x" twice)
  fieldsOf
    ( put
        person
        "/backup"
        (object ["goals" .= [object []], "contributions" .= [object []], "budgets" .= [budget, object []]])
    )
    >>= (@?= (422, ["goals[0]", "contributions[0]", "budgets[1]"]))
  limitsIn person "2026-04" >>= (@?= [Number 0, Number 5_000])

largeBackup :: Person -> Assertion
largeBackup person = do
  expect 204 (sendFile person "PUT" "/backup" (spaces (32 * megabyte + 1)))
  expect 413 (sendFile person "PUT" "/backup" (spaces (64 * megabyte + 1)))
 where
  megabyte = 1024 * 1024
  spaces size = "{" <> LazyBytes.replicate (size - 2) ' ' <> "}"

goal :: Int -> Int -> Maybe Text -> [Pair] -> Value
goal target saved deadline others =
  object $
    [ "name" .= (" Viagem " :: Text)
    , "kind" .= ("compra" :: Text)
    , "target_cents" .= target
    , "saved_cents" .= saved
    , "monthly_cents" .= (0 :: Int)
    , "deadline" .= deadline
    ]
      <> others

amount, limit :: Int -> Value
amount cents = object ["amount_cents" .= cents]
limit cents = object ["limit_cents" .= cents]

setLimit :: Person -> Text -> Int -> Assertion
setLimit person place cents = expect 204 (put person ("/budgets/" <> place) (limit cents))

limitsIn :: Person -> Text -> IO [Value]
limitsIn person month = do
  budgets <- jsonOf (get person ("/budgets/" <> month))
  pure [budgets ./ "budgets.0.limit_cents", budgets ./ "budgets.1.limit_cents"]

-- | The path of the only goal, or of the first one.
firstGoal :: Person -> IO Text
firstGoal person = do
  goals <- jsonOf (get person "/goals")
  case goals ./ "goals.0.id" of
    String identifier -> pure ("/goals/" <> identifier)
    _ -> fail "there is no goal"

savedOf :: Person -> IO Value
savedOf person = (./ "goals.0.saved_cents") <$> jsonOf (get person "/goals")

newContribution :: Text -> IO Text
newContribution path = do
  identifier <- Identifier.new
  pure (path <> "/contributions/" <> Uuid.toText identifier)

contribute :: Person -> Text -> Int -> IO Reply
contribute person path cents = newContribution path >>= \contribution -> put person contribution (amount cents)
