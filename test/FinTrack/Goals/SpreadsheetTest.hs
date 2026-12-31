module FinTrack.Goals.SpreadsheetTest (tests) where

import Data.ByteString (ByteString)
import Data.ByteString.Lazy qualified as LazyBytes
import Data.Foldable (for_)
import Data.Maybe (fromMaybe)
import Data.Text (Text)
import Data.Text qualified as Text
import Data.Text.Encoding (encodeUtf8)
import Data.UUID.Types qualified as Uuid
import FinTrack.Calendar (Date)
import FinTrack.Calendar qualified as Calendar
import FinTrack.Category (Builtin (..), Category (..), Info (..), infoOf)
import FinTrack.Goals.Budget (Budget (..), KnownCategory (..))
import FinTrack.Goals.Goal (Goal (..), Kind (..), NewGoal (..), Plan (..))
import FinTrack.Goals.Spreadsheet (write)
import FinTrack.Goals.Spreadsheet.Reading (Content (..), readFrom)
import FinTrack.Money qualified as Money
import FinTrack.Service.Problem (LineError (..))
import FinTrack.Table.Writing (CellOut (..), SheetOut (..), workbook)
import Hedgehog (Property, forAll, property, (===))
import Hedgehog.Gen qualified as Gen
import Hedgehog.Range qualified as Range
import Test.Tasty (TestTree, testGroup)
import Test.Tasty.HUnit (assertFailure, testCase, (@?=))
import Test.Tasty.Hedgehog (testProperty)

tests :: TestTree
tests =
  testGroup
    "spreadsheets"
    [ testProperty "a written file reads back" writtenReadsBack
    , testCase "a file typed by hand" $ do
        content <-
          accepted
            ( excel
                "Metas"
                [ map Label ["tipo", "NOME", "Valor alvo", "Prazo"]
                , [Label "Reserva", Label "Emergência", Amount (Money.cents 100_050), Day (date "2026-12-01")]
                , []
                ]
            )
        map (.plan.target) content.goals @?= [Money.cents 100_050]
        map (fmap Calendar.renderMonth . (.plan.deadline)) content.goals @?= [Just "2026-12"]
        map (.createdOn) content.goals @?= [today]
        content.budgets @?= []
    , testCase "every problem is told" $ do
        problems "Nome;Tipo;Valor Alvo;Prazo;Criada em\n;x;y;z;w\n"
          @?= map (2,) ["Nome", "Tipo", "Valor Alvo", "Prazo", "Criada em"]
        problems "Categoria;Mês;Alocado\npadaria;2026-13;0\n" @?= map (2,) ["Mês", "Categoria", "Alocado"]
        problems "Nome;Tipo;Valor\nA;Compra;10\nB;Compra;-1\n" @?= [(3, "Valor")]
    , testCase "the budget of a removed category comes back" $ do
        let removed = Custom (Uuid.fromWords64 1 1)
            budgets = [Budget{month = Calendar.monthOf today, category = removed, limit = Money.cents 100}]
            known =
              [ KnownCategory
                  { info = Info{category = removed, label = "", icon = "", isIncome = False}
                  , isRemoved = True
                  }
              ]
        fmap (.budgets) (readFrom known today (LazyBytes.toStrict (write [] budgets))) @?= Right budgets
    , testCase "a category in use wins over a removed one with the same name" $ do
        let named identifier isRemoved =
              KnownCategory
                { info =
                    Info{category = Custom (Uuid.fromWords64 1 identifier), label = "Pets", icon = "", isIncome = False}
                , isRemoved
                }
        for_ [[named 1 True, named 2 False], [named 2 False, named 1 True]] $ \known ->
          fmap
            (map (.category) . (.budgets))
            (readFrom known today (text "Categoria;Mês;Limite\npets;2026-04;1\n"))
            @?= Right [Custom (Uuid.fromWords64 1 2)]
    , testCase "the line of the total is left out" $ do
        for_
          [ "Meta;Valor;Prazo\nViagem;5.000,00;dez/2026\nTotal;5.000,00;\n"
          , "Meta;Tipo;Valor\nViagem;Compra;5.000,00\nTOTAL GERAL;;5.000,00\n"
          , "Meta;Tipo;Valor\nTotal;Reserva;5.000,00\n"
          ]
          $ \file -> accepted (text file) >>= \content -> length content.goals @?= 1
        budgets <- accepted (text "Categoria;Mês;Limite\noutro;2026-04;100,00\nTotal;;100,00\n")
        length budgets.budgets @?= 1
    , testCase "the files of others" $ do
        content <-
          accepted
            ( text
                "Minhas metas\nObjetivo;Valor;Guardado;Prazo\nViagem;R$ 5.000,00;1.200,50;dez/2026\n;5.000,00;;\n"
            )
        map (.plan) content.goals
          @?= [ Plan
                  { name = "Viagem"
                  , kind = Purchase
                  , target = Money.cents 500_000
                  , saved = Money.cents 120_050
                  , monthly = Money.zero
                  , deadline = Calendar.parseMonth "2026-12"
                  }
              ]
        budgets <- accepted (text "month,category,limit\n2026-04,MORADIA,1500.00\n")
        budgets.budgets
          @?= [Budget{month = Calendar.monthOf today, category = Builtin Housing, limit = Money.cents 150_000}]
    , testCase "other files are refused"
        $ for_
          [text "x", text "", excel "Plan1" [[Label "Nome"]], excel "Metas" [map Label ["Nome", "Valor"]]]
        $ \file ->
          either (map (.line)) (const []) (readFrom categories today file) @?= [0]
    ]

writtenReadsBack :: Property
writtenReadsBack = property $ do
  name <- forAll (Gen.text (Range.linear 1 50) Gen.alphaNum)
  kind <- forAll Gen.enumBounded
  target <- forAll (Gen.integral (Range.linear 1 (Money.toInteger Money.maximumAmount)))
  saved <- forAll (Gen.integral (Range.linear 0 target))
  limit <- forAll (Gen.integral (Range.linear 1 (Money.toInteger Money.maximumAmount)))
  months <- forAll (Gen.int (Range.linear 0 1_000))
  let deadline = Calendar.addMonths months (Calendar.monthOf today)
      plan =
        Plan
          { name
          , kind
          , target = Money.cents target
          , saved = Money.cents saved
          , monthly = Money.zero
          , deadline = Just deadline
          }
      budget = Budget{month = deadline, category = Builtin Other, limit = Money.cents limit}
      file = write [Goal{identifier = Uuid.nil, plan, createdOn = today}] [budget]
  readFrom categories today (LazyBytes.toStrict file)
    === Right Content{goals = [NewGoal{plan, createdOn = today}], budgets = [budget]}

accepted :: ByteString -> IO Content
accepted = either (assertFailure . show) pure . readFrom categories today

-- | The line and the column of each problem.
problems :: Text -> [(Int, Text)]
problems =
  either (map (\problem -> (problem.line, problem.column))) (const [])
    . readFrom categories today
    . text

categories :: [KnownCategory]
categories =
  [ KnownCategory{info = infoOf Other, isRemoved = False}
  , KnownCategory{info = infoOf Housing, isRemoved = False}
  ]

excel :: Text -> [[CellOut]] -> ByteString
excel name rows = LazyBytes.toStrict (workbook [SheetOut{name, widths = [], rows}])

text :: Text -> ByteString
text = encodeUtf8

today :: Date
today = date "2026-04-15"

date :: Text -> Date
date written = fromMaybe (error (Text.unpack written)) (Calendar.parseDate written)
