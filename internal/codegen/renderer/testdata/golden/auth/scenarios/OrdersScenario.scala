package org.example.scenarios

import io.gatling.core.Predef._
import io.gatling.core.structure.{ChainBuilder, ScenarioBuilder}
import org.example.cases._
import org.example.feeders._

object OrdersScenario {
  def apply(): ScenarioBuilder = new OrdersScenario().scn
}

class OrdersScenario {

  val chain: ChainBuilder = feed(OrdersFeeder.orders)
    .exec(OrdersActions.list)
    .exec(OrdersActions.inherited)
    .exec(OrdersActions.create)
    .exec(OrdersActions.byKey)
    .exec(OrdersActions.byQueryKey)

  val scn: ScenarioBuilder = scenario("Orders Scenario")
    .exec(AuthActions.authorize)
    .exec(chain)

}
