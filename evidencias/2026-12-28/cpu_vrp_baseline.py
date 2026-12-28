"""CPU baseline for the cuOpt/Colab research (2026-12-28, docs/CUOPT_COLAB.md).

Same instance as NVIDIA's cuopt-examples notebook
last_mile_delivery/cvrp_daily_deliveries.ipynb (8 locations, demands
[0,4,4,2,2,1,2,1], vehicle capacities [8,8,4]), solved three ways:
brute force (ground truth), OR-Tools CPU x2. A compatibility variant allows
location 6 only on vehicle 2 (tail-lift van).

Runs on CPU only: no GPU, no network after install. Distances/10 are exact
tenth integers, so all arithmetic is integer.

Run (DL-21: uv, exact pin; ortools 9.15.6755 published 2026-01-14, past the
7-day wait):
  uv run --no-project --with ortools==9.15.6755 python3 evidencias/2026-12-28/cpu_vrp_baseline.py
The solver is given a 3 s search limit per run; the limit is a budget, not a
stopping proof, so the brute-force optimum is the reference.
"""
import itertools
import time

DIST10 = [
    [0, 31, 50, 36, 36, 45, 36, 14],
    [31, 0, 73, 22, 64, 14, 67, 40],
    [50, 73, 0, 60, 63, 81, 51, 36],
    [36, 22, 60, 0, 72, 22, 71, 30],
    [36, 64, 63, 72, 0, 78, 14, 41],
    [45, 14, 81, 22, 78, 0, 81, 50],
    [36, 67, 51, 71, 14, 81, 0, 36],
    [14, 40, 36, 30, 41, 50, 36, 0],
]
DEMAND = [0, 4, 4, 2, 2, 1, 2, 1]
CAP = [8, 8, 4]
STOPS = list(range(1, 8))


def route_cost(route):
    if not route:
        return 0
    return DIST10[0][route[0]] + sum(DIST10[a][b] for a, b in zip(route, route[1:])) + DIST10[route[-1]][0]


def brute_force(forbidden=None):
    """forbidden: set of (location, vehicle) pairs that must not be served together."""
    best = (None, None)
    for perm in itertools.permutations(STOPS):
        # split permutation into <=3 contiguous segments, in vehicle order
        for cut1 in range(8):
            for cut2 in range(cut1, 8):
                routes = [list(perm[:cut1]), list(perm[cut1:cut2]), list(perm[cut2:])]
                if any(sum(DEMAND[s] for s in r) > CAP[v] for v, r in enumerate(routes)):
                    continue
                if forbidden and any(loc in routes[veh] for loc, veh in forbidden):
                    continue
                cost = sum(route_cost(r) for r in routes)
                if best[0] is None or cost < best[0]:
                    best = (cost, [r for r in routes])
    return best


def ortools_solve(forbidden=None, seconds=3):
    from ortools.constraint_solver import pywrapcp, routing_enums_pb2

    manager = pywrapcp.RoutingIndexManager(8, 3, 0)
    routing = pywrapcp.RoutingModel(manager)

    def dist_cb(fi, ti):
        return DIST10[manager.IndexToNode(fi)][manager.IndexToNode(ti)]

    transit = routing.RegisterTransitCallback(dist_cb)
    routing.SetArcCostEvaluatorOfAllVehicles(transit)
    routing.AddDimensionWithVehicleCapacity(
        routing.RegisterUnaryTransitCallback(lambda i: DEMAND[manager.IndexToNode(i)]),
        0, CAP, True, "demand")
    if forbidden:
        for loc, veh in forbidden:
            routing.solver().Add(routing.VehicleVar(manager.NodeToIndex(loc)) != veh)
    params = pywrapcp.DefaultRoutingSearchParameters()
    params.first_solution_strategy = routing_enums_pb2.FirstSolutionStrategy.PATH_CHEAPEST_ARC
    params.local_search_metaheuristic = routing_enums_pb2.LocalSearchMetaheuristic.GUIDED_LOCAL_SEARCH
    params.time_limit.FromSeconds(seconds)
    t0 = time.perf_counter()
    sol = routing.SolveWithParameters(params)
    elapsed = time.perf_counter() - t0
    if sol is None:
        return None, None, elapsed
    routes = []
    for v in range(3):
        idx = routing.Start(v)
        route = []
        while not routing.IsEnd(idx):
            route.append(manager.IndexToNode(idx))
            idx = sol.Value(routing.NextVar(idx))
        routes.append(route[1:])  # drop leading depot
    return sol.ObjectiveValue(), routes, elapsed


for label, forbidden in [("plain CVRP (NVIDIA notebook instance)", None),
                         ("compat variant: loc 6 only on vehicle 2 (tail-lift van)", {(6, 0), (6, 1)})]:
    bcost, broutes = brute_force(forbidden)
    print(f"{label}")
    print(f"  brute force optimum: cost={bcost/10:.1f} routes={[[s for s in r] for r in broutes]}")
    for run in (1, 2):
        ocost, oroutes, elapsed = ortools_solve(forbidden)
        match = "MATCH" if ocost == bcost else "MISMATCH"
        print(f"  ortools run{run}: cost={ocost/10:.1f} routes={oroutes} {match} ({elapsed:.2f}s)")
print("done")
